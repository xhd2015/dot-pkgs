// Package merge synchronises a checkout with a remote branch using merge only,
// and hands conflicts to a caller-supplied resolver.
//
// Merge, never rebase: a rebase replays local commits one at a time and a
// conflict can appear on any of them, while a merge has exactly one stop. That
// makes "resolve the conflict and finish" a bounded job a resolver can do.
//
// The order matters and is the reason this package exists. Git refuses to merge
// when local changes overlap the incoming commit, and it refuses *before* it
// detects a conflict, so a resolver injected here would never run. Callers must
// commit first; Sync reports ErrDirtyOverlap when they have not, so the mistake
// is loud instead of silently unscheduled.
//
// Sync never touches the index or the commit itself on the resolver's behalf
// beyond staging the resolved paths: the same contract as the repository-level
// on-conflict resolver in the sibling rebasehook package.
package merge

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/xhd2015/dot-pkgs/go-pkgs/git/cmd"
)

// Error classes. They are separate because callers act differently: a dirty
// overlap is a caller bug to fix, a conflict is a resolver problem, and a
// rejection is a race to retry.
var (
	// ErrDirtyOverlap reports uncommitted changes that the incoming commit also
	// touches. Sync cannot proceed: git would abort before conflict detection.
	ErrDirtyOverlap = errors.New("uncommitted changes overlap the incoming commit")
	// ErrDirtyWorktree reports dirty changes that git refuses to merge over,
	// even though they do not overlap the incoming commit (e.g. an untracked file
	// the merge wants to create).
	ErrDirtyWorktree = errors.New("worktree has uncommitted changes")
	// ErrConflict reports unresolved paths: no resolver, a resolver that failed,
	// or one that ran out of rounds.
	ErrConflict = errors.New("merge conflict")
	// ErrPushRejected reports a push that stayed rejected after every attempt.
	ErrPushRejected = errors.New("push rejected")
)

// DefaultMaxAttempts bounds the fetch/merge/push cycle. Each attempt follows a
// rejection, so a peer committing faster than this cannot livelock us.
const DefaultMaxAttempts = 3

// DefaultTimeout bounds one resolver invocation.
const DefaultTimeout = 2 * time.Minute

// Conflict describes one unmerged path handed to the resolver.
type Conflict struct {
	// Path is repo-relative and slash-separated.
	Path string
	// Binary is true when content merging is meaningless (image, archive, …).
	// The resolver is not asked about these: Sync takes "ours" and warns.
	Binary bool
	// Reason explains a non-content conflict ("both added", "deleted by them").
	Reason string
}

// ResolveFunc fixes conflicts in place. It must edit files only: no `git add`,
// no `git commit`, no `git merge --continue`. Sync stages and commits afterwards,
// which keeps the resolver a pure transformation and makes its failures
// reviewable (the conflicted tree is still there when it returns an error).
type ResolveFunc func(ctx context.Context, dir string, conflicts []Conflict) error

// Options configures Sync.
type Options struct {
	// Dir is the checkout. Required.
	Dir string
	// Remote and Branch name the upstream; "origin" and "master" by default.
	Remote string
	Branch string
	// Message is the merge commit's subject. Empty uses a generated one.
	Message string
	// Push sends the resulting tip to the remote branch when true.
	Push bool
	// PublishForeign controls whether locally-ahead commits reach the remote
	// branch. The remote branch is a shared integration branch that every
	// producer publishes into, so publishing is the default; a caller that must
	// not act for someone else sets it to false.
	PublishForeign bool
	// Resolve handles text conflicts. Nil means "no resolver": a conflict leaves
	// the merge aborted and returns ErrConflict.
	Resolve ResolveFunc
	// IgnoreDirty names uncommitted paths that must not block the merge.
	//
	// A caller that already classifies its tree ("may an automatic commit stage
	// this?") has to ask the same question here ("may we merge over this?"), or
	// dirt nobody will ever commit -- a binary, a checkout-local state file --
	// blocks syncing forever and the reader silently stops receiving updates.
	//
	// An ignored path that the incoming commits also touch still fails as
	// ErrDirtyOverlap: git refuses that merge for a real reason, and lowering the
	// gate would only move the failure to a message nobody can act on.
	//
	// Nil keeps the strict behaviour: every dirty path blocks.
	IgnoreDirty func(ctx context.Context, dir string) ([]string, error)
	// Config holds extra git config for every invocation, as "key=value"
	// entries, applied with -c. Unattended callers pass
	// "core.hooksPath=<empty dir>" so a developer's global hooks cannot fail an
	// automatic commit or push.
	Config []string
	// MaxAttempts overrides DefaultMaxAttempts.
	MaxAttempts int
	// Timeout bounds one resolver call (0 → DefaultTimeout).
	Timeout time.Duration
}

// Result reports what Sync did, so callers can log a truthful line and push the
// same commit they merged.
type Result struct {
	// Tip is the resulting HEAD. Both the feature branch and the target branch
	// must be pushed from this value: after a merge commit, the pre-merge commit
	// is no longer a descendant of the target and pushing it is rejected.
	Tip string
	// Short is the abbreviated Tip.
	Short string
	// Synced is true when the target branch moved into HEAD during this call.
	Synced bool
	// Incoming is how many commits arrived from the target branch.
	Incoming int
	// MergeCommit is the merge commit Sync created, empty for a fast-forward.
	MergeCommit string
	// Resolved lists the paths the resolver cleared.
	Resolved []string
	// Ignored lists dirty paths that did not block the merge because
	// Options.IgnoreDirty named them. Reported so "merged anyway" is never silent.
	Ignored []string
	// Blocked lists the dirty paths that stopped the merge, when they did. The
	// error text carries a count (or the first five names) for a log line; this is
	// the complete set, so a caller can write a record an operator can act on.
	Blocked []string
	// Foreign is how many commits were already on HEAD and absent from the target
	// before Sync merged anything.
	Foreign int
	// Pushed is true when the tip was published to the target branch.
	Pushed bool
	// Attempts is how many fetch/merge/push cycles ran.
	Attempts int
}

// Sync fetches the target branch, merges it into the current checkout (fast
// forward when possible, a merge commit otherwise), resolves conflicts through
// opts.Resolve, and optionally pushes the result.
func Sync(ctx context.Context, opts Options, log io.Writer) (*Result, error) {
	if strings.TrimSpace(opts.Dir) == "" {
		return nil, fmt.Errorf("merge: Options.Dir is required")
	}
	log = writerOrDiscard(log)
	remote, branch := remoteBranch(opts)
	target := remote + "/" + branch
	maxAttempts := opts.MaxAttempts
	if maxAttempts <= 0 {
		maxAttempts = DefaultMaxAttempts
	}
	res := &Result{}
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		res.Attempts = attempt
		if attempt > 1 {
			fmt.Fprintf(log, "notice: %s: retry %d/%d after a rejected push\n", "merge", attempt, maxAttempts)
		}
		if err := run(ctx, opts, log, remote, target, res); err != nil {
			return res, err
		}
		if !opts.Push {
			return res, nil
		}
		if res.Foreign > 0 && !opts.PublishForeign {
			fmt.Fprintf(log, "warning: %d local commit(s) not published (--no-publish-foreign-commits)\n", res.Foreign)
			return res, nil
		}
		err := push(ctx, opts, res.Tip+":refs/heads/"+branch)
		if err == nil {
			res.Pushed = true
			tip, _ := cmd.Run(ctx, opts.Dir, "rev-parse", "--short", res.Tip)
			fmt.Fprintf(log, "notice: %s: pushed %s → %s\n", "merge", branch, tip)
			return res, nil
		}
		if !isNonFastForward(err) {
			return res, fmt.Errorf("merge: push %s: %w", branch, err)
		}
		// A peer pushed between our fetch and our push. Everything we committed is
		// safe; go round again and merge their commit.
		fmt.Fprintf(log, "notice: %s: push rejected (remote moved); re-merging\n", "merge")
	}
	return res, fmt.Errorf("%w after %d attempt(s); commit %s kept locally", ErrPushRejected, maxAttempts, res.Short)
}

// run performs one fetch/merge cycle and fills res.
func run(ctx context.Context, opts Options, log io.Writer, remote, target string, res *Result) error {
	dir := opts.Dir
	if _, err := git(ctx, opts, dir, "fetch", remote, branchName(target)); err != nil {
		return fmt.Errorf("merge: fetch %s: %w", target, err)
	}
	targetSHA, err := git(ctx, opts, dir, "rev-parse", "--verify", target)
	if err != nil {
		return fmt.Errorf("merge: %s not found after fetch: %w", target, err)
	}
	headSHA, err := git(ctx, opts, dir, "rev-parse", "HEAD")
	if err != nil {
		return fmt.Errorf("merge: rev-parse HEAD: %w", err)
	}
	syncTip(ctx, dir, res)

	// Local-only commits: what this checkout has that the target does not. Counted
	// before merging so the log can say how much of the published tip is not this
	// run's work.
	if _, ahead, cerr := countCommits(ctx, dir, target, "HEAD"); cerr == nil {
		res.Foreign = ahead
	}

	if strings.TrimSpace(headSHA) == strings.TrimSpace(targetSHA) {
		return nil
	}
	targetInHead, err := isAncestor(ctx, dir, targetSHA, headSHA)
	if err != nil {
		return err
	}
	if targetInHead {
		// HEAD already contains the target: a merge commit would be empty.
		return nil
	}

	incoming, err := revList(ctx, dir, headSHA+".."+targetSHA)
	if err != nil {
		return err
	}
	res.Incoming = len(incoming)
	incomingPaths, err := revListPaths(ctx, dir, headSHA, targetSHA)
	if err != nil {
		return err
	}

	// Refuse before git aborts mid-way with a message the operator cannot act on:
	// git's own refusal arrives before conflict detection, so the resolver would
	// never run and the caller would look broken.
	if err := checkDirty(ctx, opts, dir, incomingPaths, res); err != nil {
		return err
	}

	headInTarget, err := isAncestor(ctx, dir, headSHA, targetSHA)
	if err != nil {
		return err
	}
	if headInTarget {
		// Pure fast-forward: no merge commit, no conflict, no resolver.
		if _, ferr := git(ctx, opts, dir, "merge", "--ff-only", target); ferr != nil {
			return fmt.Errorf("merge: ff-only %s: %w", target, ferr)
		}
		res.Synced = true
		res.Incoming = len(incoming)
		syncTip(ctx, dir, res)
		return nil
	}

	// Diverged histories: the one stop where a resolver can be needed.
	if err := mergeNoFF(ctx, opts, log, target, res); err != nil {
		return err
	}
	res.Synced = true
	syncTip(ctx, dir, res)
	return nil
}

func mergeNoFF(ctx context.Context, opts Options, log io.Writer, target string, res *Result) error {
	dir := opts.Dir
	msg := strings.TrimSpace(opts.Message)
	if msg == "" {
		msg = fmt.Sprintf("merge %s into %s", target, branchName(""))
	}
	_, err := git(ctx, opts, dir, "merge", "--no-ff", "-m", msg, target)
	if err == nil {
		commit, _ := git(ctx, opts, dir, "rev-parse", "--short", "HEAD")
		res.MergeCommit = commit
		return nil
	}
	conflicts, cerr := UnmergedPaths(ctx, dir)
	if cerr != nil {
		return cerr
	}
	if len(conflicts) == 0 {
		// Not a conflict: a dirty worktree git refused to merge over, or a real
		// failure. Reporting it as ErrConflict would send the caller looking for a
		// resolver that could never help.
		_ = abort(ctx, dir)
		return fmt.Errorf("%w: %v", ErrDirtyWorktree, err)
	}
	if opts.Resolve == nil {
		_ = abort(ctx, dir)
		return fmt.Errorf("%w: %d unmerged path(s) and no resolver configured: %s",
			ErrConflict, len(conflicts), strings.Join(conflictPaths(conflicts), ", "))
	}
	resolved, rerr := resolveAll(ctx, opts, log, conflicts)
	if rerr != nil {
		_ = abort(ctx, dir)
		return rerr
	}
	res.Resolved = resolved
	if err := continueMerge(ctx, opts, resolved); err != nil {
		_ = abort(ctx, dir)
		return err
	}
	commit, _ := git(ctx, opts, dir, "rev-parse", "--short", "HEAD")
	res.MergeCommit = commit
	return nil
}

func resolveAll(ctx context.Context, opts Options, log io.Writer, conflicts []Conflict) ([]string, error) {
	dir := opts.Dir
	var resolved []string
	var text []Conflict
	for _, c := range conflicts {
		if !c.Binary {
			text = append(text, c)
			continue
		}
		// Content merging is meaningless here, and these files are exactly the
		// ones the automatic committer never publishes. Keep the local copy so the
		// other side's binary does not silently replace what is on disk.
		if _, err := git(ctx, opts, dir, "checkout", "--ours", "--", c.Path); err != nil {
			if _, err := git(ctx, opts, dir, "rm", "-q", "--", c.Path); err != nil {
				return resolved, fmt.Errorf("%w: binary %s cannot be resolved: %v", ErrConflict, c.Path, err)
			}
		}
		fmt.Fprintf(log, "warning: %s conflict resolved to the local copy (binary content)\n", c.Path)
		resolved = append(resolved, c.Path)
	}
	if len(text) > 0 {
		timeout := opts.Timeout
		if timeout <= 0 {
			timeout = DefaultTimeout
		}
		callCtx, cancel := context.WithTimeout(ctx, timeout)
		err := opts.Resolve(callCtx, dir, text)
		cancel()
		if err != nil {
			return resolved, fmt.Errorf("%w: resolver failed: %v", ErrConflict, err)
		}
		if left := markersIn(ctx, dir, paths(text)); len(left) > 0 {
			return resolved, fmt.Errorf("%w: resolver left conflict markers in %s", ErrConflict, strings.Join(left, ", "))
		}
		for _, c := range text {
			resolved = append(resolved, c.Path)
		}
	}
	sort.Strings(resolved)
	return resolved, nil
}

// continueMerge stages the paths the resolver cleared and commits the merge.
//
// Staging comes first and the unmerged check second: a path stays "unmerged" in
// the index until it is added, so checking first would report every resolved file
// as still conflicted.
func continueMerge(ctx context.Context, opts Options, resolved []string) error {
	dir := opts.Dir
	if len(resolved) > 0 {
		if _, err := git(ctx, opts, dir, append([]string{"add", "-A", "--"}, resolved...)...); err != nil {
			return fmt.Errorf("merge: stage resolved paths: %w", err)
		}
	}
	remaining, err := UnmergedPaths(ctx, dir)
	if err != nil {
		return err
	}
	if len(remaining) > 0 {
		return fmt.Errorf("%w: %d path(s) still unmerged: %s",
			ErrConflict, len(remaining), strings.Join(conflictPaths(remaining), ", "))
	}
	if _, err := git(ctx, opts, dir, "commit", "--no-edit", "--quiet"); err != nil {
		return fmt.Errorf("merge: commit resolved merge: %w", err)
	}
	return nil
}

// UnmergedPaths lists the conflicted paths, with a binary hint per path.
func UnmergedPaths(ctx context.Context, dir string) ([]Conflict, error) {
	raw, err := cmd.Run(ctx, dir, "diff", "--name-only", "--diff-filter=U", "-z")
	if err != nil {
		return nil, fmt.Errorf("merge: list unmerged paths: %w", err)
	}
	var out []Conflict
	for _, p := range strings.Split(raw, "\x00") {
		if strings.TrimSpace(p) == "" {
			continue
		}
		out = append(out, Conflict{Path: p, Binary: isBinaryPath(filepath.Join(dir, filepath.FromSlash(p))), Reason: "content"})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, nil
}

// InProgress reports whether a merge is stopped in dir, which every caller must
// check before starting another git mutation.
func InProgress(dir string) bool {
	gitPath, ok := gitPathOf(dir, "MERGE_HEAD")
	if !ok {
		return false
	}
	_, err := os.Stat(gitPath)
	return err == nil
}

func gitPathOf(dir, name string) (string, bool) {
	out, err := cmd.Run(context.Background(), dir, "rev-parse", "--git-path", name)
	if err != nil {
		return "", false
	}
	p := strings.TrimSpace(out)
	if p == "" {
		return "", false
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(dir, filepath.FromSlash(p))
		// path.Join is slash-only; on Windows git already returns a native path
		// when it is absolute, and this branch keeps POSIX behaviour elsewhere.
	}
	return p, true
}

// checkDirty refuses to merge when uncommitted changes would be overwritten,
// naming the files. The check is explicit so the caller sees "commit first"
// instead of git's abort, which arrives before conflict detection and would make
// the resolver look broken.
//
// The overlap test runs first and sees every dirty path, ignored or not: git
// refuses a merge over a file the incoming commits touch, so a policy list must not
// launder it. Only when nothing overlaps does Options.IgnoreDirty decide, and the
// paths it names stop being blockers so dirt no automatic commit may stage cannot
// stop the sync.
func checkDirty(ctx context.Context, opts Options, dir string, incoming []string, res *Result) error {
	raw, err := cmd.Run(ctx, dir, "status", "--porcelain=v1", "-z", "--untracked-files=all")
	if err != nil {
		return fmt.Errorf("merge: status: %w", err)
	}
	dirty := map[string]bool{}
	for _, field := range strings.Split(raw, "\x00") {
		if len(field) < 4 {
			continue
		}
		status, p := field[:2], field[3:]
		// Deleted locally counts: merging a version that still has the file is a
		// conflict the merge itself handles, not a precondition failure.
		if strings.ContainsRune(status, 'D') {
			continue
		}
		dirty[p] = true
	}
	if len(dirty) == 0 {
		return nil
	}
	// Overlap is tested against EVERY dirty path, ignored or not. A file the
	// incoming commits also touch cannot be merged over, whatever policy the
	// caller has about committing it -- git itself refuses.
	var overlap []string
	for _, p := range incoming {
		if _, ok := dirty[p]; ok {
			overlap = append(overlap, p)
		}
	}
	if len(overlap) > 0 {
		if res != nil {
			res.Blocked = append([]string(nil), overlap...)
		}
		return reportOverlap(overlap)
	}

	// No overlap: only policy decides. Paths the caller refuses to commit are
	// reported and skipped, so dirt that will never be staged cannot block the
	// sync forever.
	ignored, ignoreErr := resolveIgnoredDirty(ctx, opts, dir)
	if ignoreErr != nil {
		// A classifier that cannot answer must not widen the gate: fall back to
		// the strict behaviour rather than merging over something unknown.
		ignored = nil
	}
	var ignoredHit []string
	for p := range dirty {
		if ignored[p] {
			ignoredHit = append(ignoredHit, p)
		}
	}
	sort.Strings(ignoredHit)
	if res != nil {
		res.Ignored = ignoredHit
	}
	if remaining := len(dirty) - len(ignoredHit); remaining > 0 {
		if res != nil {
			blocking := make([]string, 0, remaining)
			for p := range dirty {
				if !ignored[p] {
					blocking = append(blocking, p)
				}
			}
			sort.Strings(blocking)
			res.Blocked = blocking
		}
		return fmt.Errorf("%w: commit or stash them before syncing (%d path(s))", ErrDirtyWorktree, remaining)
	}
	return nil
}

// reportOverlap is the shared wording for the overlap refusal.
func reportOverlap(overlap []string) error {
	sort.Strings(overlap)
	const shown = 5
	if len(overlap) > shown {
		return fmt.Errorf("%w: %s (+%d more); commit before syncing",
			ErrDirtyOverlap, strings.Join(overlap[:shown], ", "), len(overlap)-shown)
	}
	return fmt.Errorf("%w: %s; commit before syncing", ErrDirtyOverlap, strings.Join(overlap, ", "))
}

// resolveIgnoredDirty asks the caller which dirty paths it refuses to commit, and
// returns them as a set. A nil filter (or a nil result) means nothing is ignored,
// which is the strict behaviour every caller had before the field existed.
func resolveIgnoredDirty(ctx context.Context, opts Options, dir string) (map[string]bool, error) {
	if opts.IgnoreDirty == nil {
		return nil, nil
	}
	paths, err := opts.IgnoreDirty(ctx, dir)
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(paths))
	for _, p := range paths {
		p = strings.TrimSpace(filepath.ToSlash(p))
		if p != "" {
			out[p] = true
		}
	}
	return out, nil
}

func markersIn(ctx context.Context, dir string, paths []string) []string {
	var out []string
	for _, p := range paths {
		body, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(p)))
		if err != nil {
			continue
		}
		if hasMarkers(string(body)) {
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out
}

func hasMarkers(body string) bool {
	for _, line := range strings.Split(body, "\n") {
		if strings.HasPrefix(line, "<<<<<<<") || strings.HasPrefix(line, ">>>>>>>") {
			return true
		}
		if strings.TrimRight(line, " \t\r") == "=======" {
			return true
		}
	}
	return false
}

func isBinaryPath(full string) bool {
	info, err := os.Stat(full)
	if err != nil || info.IsDir() {
		return false
	}
	f, err := os.Open(full)
	if err != nil {
		return false
	}
	defer f.Close()
	buf := make([]byte, 512)
	n, _ := io.ReadFull(f, buf)
	for _, b := range buf[:n] {
		if b == 0 {
			return true
		}
	}
	return false
}

func paths(cs []Conflict) []string {
	out := make([]string, 0, len(cs))
	for _, c := range cs {
		out = append(out, c.Path)
	}
	return out
}

func conflictPaths(cs []Conflict) []string { return paths(cs) }

func push(ctx context.Context, opts Options, refspec string) error {
	_, err := git(ctx, opts, opts.Dir, "push", "origin", refspec)
	return err
}

func isNonFastForward(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	// "cannot lock ref … is at X but expected Y" is what a concurrent push produces
	// for the same window as "[rejected] non-fast-forward"; both mean "re-fetch and
	// merge the peer's commit", so both are retryable.
	return strings.Contains(msg, "non-fast-forward") ||
		strings.Contains(msg, "fetch first") ||
		strings.Contains(msg, "updates were rejected") ||
		strings.Contains(msg, "cannot lock ref") ||
		strings.Contains(msg, "but expected")
}

// isAncestor answers whether ancestor is contained in descendant. git exits 1
// for "no", which the cmd package reports as ok=false with a nil error.
func isAncestor(ctx context.Context, dir, ancestor, descendant string) (bool, error) {
	_, ok, err := cmd.RunOptional(ctx, dir, "merge-base", "--is-ancestor", ancestor, descendant)
	if err != nil {
		return false, fmt.Errorf("merge: merge-base --is-ancestor: %w", err)
	}
	return ok, nil
}

func countCommits(ctx context.Context, dir, from, to string) (behind, ahead int, err error) {
	out, err := cmd.Run(ctx, dir, "rev-list", "--left-right", "--count", from+"..."+to)
	if err != nil {
		return 0, 0, err
	}
	_, _ = fmt.Sscanf(strings.TrimSpace(out), "%d %d", &behind, &ahead)
	return behind, ahead, nil
}

// revListPaths lists the files the incoming range touches. Comparing dirt against
// commit ids instead of paths is the kind of mistake that silently disables this
// check, so the two live in separately named helpers.
func revListPaths(ctx context.Context, dir, from, to string) ([]string, error) {
	out, err := cmd.Run(ctx, dir, "diff", "--name-only", "-z", from, to)
	if err != nil {
		return nil, fmt.Errorf("merge: diff --name-only %s..%s: %w", from, to, err)
	}
	var paths []string
	for _, p := range strings.Split(out, "\x00") {
		if p = strings.TrimSpace(p); p != "" {
			paths = append(paths, p)
		}
	}
	return paths, nil
}

func revList(ctx context.Context, dir, rng string) ([]string, error) {
	out, err := cmd.Run(ctx, dir, "rev-list", rng)
	if err != nil {
		return nil, fmt.Errorf("merge: rev-list %s: %w", rng, err)
	}
	var commits []string
	for _, line := range strings.Split(out, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			commits = append(commits, line)
		}
	}
	return commits, nil
}

func abort(ctx context.Context, dir string) error {
	_, err := cmd.Run(ctx, dir, "merge", "--abort")
	return err
}

func syncTip(ctx context.Context, dir string, res *Result) {
	tip, err := cmd.Run(ctx, dir, "rev-parse", "HEAD")
	if err != nil {
		return
	}
	res.Tip = strings.TrimSpace(tip)
	short, shem := cmd.Run(ctx, dir, "rev-parse", "--short", "HEAD")
	if shem == nil {
		res.Short = strings.TrimSpace(short)
	}
}

// git runs one git command with the caller's config applied.
func git(ctx context.Context, opts Options, dir string, args ...string) (string, error) {
	if len(opts.Config) == 0 {
		return cmd.Run(ctx, dir, args...)
	}
	prefixed := make([]string, 0, len(opts.Config)*2+len(args))
	for _, kv := range opts.Config {
		prefixed = append(prefixed, "-c", kv)
	}
	prefixed = append(prefixed, args...)
	return cmd.Run(ctx, dir, prefixed...)
}

func gitOptional(ctx context.Context, opts Options, dir string, args ...string) (string, bool, error) {
	if len(opts.Config) == 0 {
		return cmd.RunOptional(ctx, dir, args...)
	}
	prefixed := make([]string, 0, len(opts.Config)*2+len(args))
	for _, kv := range opts.Config {
		prefixed = append(prefixed, "-c", kv)
	}
	prefixed = append(prefixed, args...)
	return cmd.RunOptional(ctx, dir, prefixed...)
}

func remoteBranch(opts Options) (string, string) {
	remote := strings.TrimSpace(opts.Remote)
	if remote == "" {
		remote = "origin"
	}
	branch := strings.TrimSpace(opts.Branch)
	if branch == "" {
		branch = "master"
	}
	return remote, branch
}

func branchName(target string) string {
	if i := strings.Index(target, "/"); i >= 0 {
		return target[i+1:]
	}
	return target
}

func writerOrDiscard(w io.Writer) io.Writer {
	if w == nil {
		return io.Discard
	}
	return w
}
