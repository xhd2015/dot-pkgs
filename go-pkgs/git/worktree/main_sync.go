package worktree

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/xhd2015/gitops/git"
)

// DefaultFetchTimeout is the budget for the pre-land fetch of main's upstream.
// A real fetch of a nearby remote costs about a second, so five seconds leaves
// room for a slow network while still failing long before a hanging fetch
// reads as "wrk is stuck".
const DefaultFetchTimeout = 5 * time.Second

// DefaultRequiredFetchTimeout is the budget when the caller explicitly asked to
// fetch. A caller that demanded freshness accepts waiting; a minute covers a
// slow link without hiding a broken proxy forever.
const DefaultRequiredFetchTimeout = 60 * time.Second

// FetchFailureMode says what an unusable fetch means to the caller.
type FetchFailureMode int

const (
	// FetchWarn treats an unreachable upstream as advisory: main-sync is
	// skipped and the land proceeds on the local tracking ref. This is the
	// default, because a land does not need the upstream to be reachable.
	FetchWarn FetchFailureMode = iota
	// FetchFail treats an unreachable upstream as fatal: the caller asked for
	// freshness, so landing on a possibly stale ref is not acceptable.
	FetchFail
)

// MainSyncPolicy configures how main is refreshed from its upstream.
type MainSyncPolicy struct {
	// FetchTimeout bounds the fetch. Zero uses DefaultFetchTimeout, or
	// DefaultRequiredFetchTimeout when FetchFailure is FetchFail.
	FetchTimeout time.Duration
	// FetchFailure decides what an unreachable upstream means.
	FetchFailure FetchFailureMode
	// Disabled turns the whole refresh off: no fetch, no replay, no warning.
	// It is the --no-fetch switch, for a caller who knows main is current or
	// does not care and wants no network call at all.
	Disabled bool
}

// Timeout resolves the effective fetch budget.
func (p MainSyncPolicy) Timeout() time.Duration {
	if p.FetchTimeout > 0 {
		return p.FetchTimeout
	}
	if p.FetchFailure == FetchFail {
		return DefaultRequiredFetchTimeout
	}
	return DefaultFetchTimeout
}

// MainSyncOutcome is what the refresh did to main.
type MainSyncOutcome string

const (
	// MainSyncUpToDate means main already held every upstream commit.
	MainSyncUpToDate MainSyncOutcome = "up-to-date"
	// MainSyncFastForwarded means main was behind and is now level with the
	// upstream. The replay was a pure fast-forward: no local commit changed.
	MainSyncFastForwarded MainSyncOutcome = "fast-forwarded"
	// MainSyncRebased means main was diverged and its commits were replayed
	// onto the upstream tip.
	MainSyncRebased MainSyncOutcome = "rebased"
	// MainSyncSkippedTimeout means the fetch did not finish inside the budget,
	// so the relation could not be learned and nothing was touched.
	MainSyncSkippedTimeout MainSyncOutcome = "skipped-timeout"
	// MainSyncSkippedError means the fetch failed, so nothing was touched.
	MainSyncSkippedError MainSyncOutcome = "skipped-error"
	// MainSyncSkippedNoRemote means the checkout has no resolvable upstream.
	MainSyncSkippedNoRemote MainSyncOutcome = "skipped-no-remote"
	// MainSyncDisabled means the caller turned the refresh off.
	MainSyncDisabled MainSyncOutcome = "disabled"
)

// Skipped reports whether main was left untouched.
func (o MainSyncOutcome) Skipped() bool {
	switch o {
	case MainSyncSkippedTimeout, MainSyncSkippedError, MainSyncSkippedNoRemote, MainSyncDisabled:
		return true
	}
	return false
}

// MainSyncResult reports what the refresh decided.
type MainSyncResult struct {
	Outcome MainSyncOutcome
	// UpstreamRef is the remote-tracking ref the sync compared against, when
	// one could be resolved.
	UpstreamRef string
	// Commands is the plan: the bounded fetch always, plus the replay when the
	// relation called for one. A dry-run prints this without running the replay.
	Commands []PlannedCommand
	// Warning is the advisory sentence for a skipped sync. Empty otherwise.
	Warning string
}

// Skipped reports whether main was left untouched.
func (r MainSyncResult) Skipped() bool { return r.Outcome.Skipped() }

// MainSync refreshes main from its upstream and reports what happened.
//
// The only network command is the fetch, and it is bounded. When the fetch does
// not produce a usable upstream ref:
//
//	FetchWarn -> main is untouched, Result.Warning says so, error is nil
//	FetchFail -> main is untouched, the error names the budget and the ways out
//
// When the fetch did work, main is level with, ahead of, or behind the upstream
// tip. Ahead and level are no-ops, which is the case an unconditional replay
// used to flatten. Behind and diverged replay main onto the upstream as a try:
// a conflict aborts the replay, main keeps its commits, and the error is always
// returned regardless of FetchFailure — an unreachable remote is a network
// problem, but a conflicting replay is a real one.
func MainSync(mainRepo string, policy MainSyncPolicy) (MainSyncResult, error) {
	result, err := planMainSync(mainRepo, policy)
	if err != nil || result.Skipped() {
		return result, err
	}
	for _, c := range result.Commands {
		if c.Done {
			continue // already ran while planning
		}
		if err := IsClean(mainRepo); err != nil {
			return result, fmt.Errorf("main-sync: %w", err)
		}
		if _, err := runPlannedCommand(c, "main-sync"); err != nil {
			return result, fmt.Errorf("main-sync: %w", err)
		}
	}
	return result, nil
}

// planMainSync runs the bounded fetch, compares main with the upstream tip, and
// returns the commands the relation calls for. It does not run the replay.
//
// The fetch always runs, even for a dry-run: it only moves remote-tracking refs
// and FETCH_HEAD, and it is the only way to learn the real relation. Without it
// a dry-run cannot say whether main would be rewritten, so it would promise a
// land the real run might refuse.
func planMainSync(mainRepo string, policy MainSyncPolicy) (MainSyncResult, error) {
	var result MainSyncResult
	if policy.Disabled {
		result.Outcome = MainSyncDisabled
		return result, nil
	}

	branch, err := ReadBranch(mainRepo)
	if err != nil {
		return result, err
	}
	remote, remoteBranch, err := ResolveBranchUpstream(mainRepo, branch)
	if err != nil {
		if errors.Is(err, errNoRemoteSync) {
			result.Outcome = MainSyncSkippedNoRemote
			return result, nil
		}
		return result, err
	}
	upstreamRef := remote + "/" + remoteBranch
	result.UpstreamRef = upstreamRef

	fetch := PlannedCommand{Dir: mainRepo, Args: []string{"fetch", remote, remoteBranch}, Done: true}
	timeout := policy.Timeout()
	if err := runFetchBounded(mainRepo, remote, remoteBranch, timeout); err != nil {
		reason := fetchFailureReason(err, remote, remoteBranch, timeout)
		if policy.FetchFailure == FetchFail {
			return result, &FetchError{Reason: reason}
		}
		result.Commands = []PlannedCommand{fetch}
		result.Outcome = MainSyncSkippedError
		if isTimeout(err) {
			result.Outcome = MainSyncSkippedTimeout
		}
		result.Warning = fmt.Sprintf("main-sync skipped: %s; landing on the local tracking ref", reason)
		return result, nil
	}

	compare, err := git.CompareBranches(mainRepo, "HEAD", upstreamRef)
	if err != nil {
		return result, fmt.Errorf("main-sync: compare main with %s: %w", upstreamRef, err)
	}

	switch compare.Relation {
	case git.BranchRelationSame, git.BranchRelationBIsAncestorOfA:
		// Level with, or ahead of, the upstream: main already carries every
		// commit the remote has. There is nothing to replay.
		result.Commands = []PlannedCommand{fetch}
		result.Outcome = MainSyncUpToDate
		return result, nil
	case git.BranchRelationAIsAncestorOfB:
		// Main is strictly behind: replaying its own commits over the upstream
		// tip is a pure fast-forward — no commit of main's is rewritten.
		result.Outcome = MainSyncFastForwarded
	case git.BranchRelationDiverged:
		// Both sides moved. The replay is a try: a conflict aborts it, so main
		// keeps its commits and its tree.
		result.Outcome = MainSyncRebased
	default:
		return result, fmt.Errorf("main-sync: unknown relation between main %q and %s", branch, upstreamRef)
	}
	result.Commands = []PlannedCommand{fetch, {Dir: mainRepo, Args: []string{"rebase", upstreamRef}}}
	return result, nil
}

// FetchError is the fatal failure of a fetch the caller required (FetchFail).
//
// Error() is the sentence a CLI prints: it names --fetch-timeout, the flag that
// raises the budget. A caller whose reader cannot pass a flag (a web UI, a
// pipeline warning) reads Reason, which is the same fact without that advice.
// Both forms come from one reason string so the two never drift.
type FetchError struct {
	Reason string
}

func (e *FetchError) Error() string {
	return fmt.Sprintf("main-sync: %s; raise it with --fetch-timeout <duration>, or check your network/proxy", e.Reason)
}

// fetchFailureReason shapes the one clause both the warning and FetchError use:
// "git fetch <remote> <branch> failed", or with the elapsed budget when the
// fetch timed out.
func fetchFailureReason(err error, remote, branch string, timeout time.Duration) string {
	reason := "failed"
	if isTimeout(err) {
		reason = fmt.Sprintf("timed out after %s", timeout)
	}
	return fmt.Sprintf("git fetch %s %s %s", remote, branch, reason)
}

// isTimeout reports whether err is a deadline exceeded, from either the context
// or a killed process.
func isTimeout(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return strings.Contains(exitErr.Error(), "killed")
	}
	return strings.Contains(err.Error(), "timed out") ||
		strings.Contains(err.Error(), "deadline exceeded")
}

// runFetchBounded runs one bounded git fetch.
//
// This is the package's only network call a user can sit and wait on, so it is
// also the only one that must respond to a deadline. The git cmd helpers
// elsewhere in this module accept a context without honouring cancellation;
// os/exec.CommandContext is used directly here for that reason.
//
// A killed fetch leaves no lock behind: git writes refs through a temporary
// file and removes it on exit, and a fetch that never got to write leaves only
// an empty FETCH_HEAD.
func runFetchBounded(dir, remote, branch string, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	args := []string{"-C", dir, "fetch", remote, branch}
	logGitVerbose(args)
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Env = append(cmd.Environ(), "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.CombinedOutput()
	if ctx.Err() == context.DeadlineExceeded {
		return context.DeadlineExceeded
	}
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			return err
		}
		return fmt.Errorf("%w: %s", err, msg)
	}
	return nil
}
