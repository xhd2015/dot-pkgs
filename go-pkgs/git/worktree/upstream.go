package worktree

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/xhd2015/dot-pkgs/go-pkgs/git/cmd"
	"github.com/xhd2015/gitops/git"
)

// errNoRemoteSync means the checkout has no configured upstream and no origin
// remote, so remote main-sync cannot run. Callers treat this as skip.
var errNoRemoteSync = errors.New("no upstream and no origin remote")

// ResolveBranchUpstream returns the remote and remote branch for repo's branch.
// Prefer branch.<name>.remote + branch.<name>.merge; else origin + branch when
// the origin remote exists.
func ResolveBranchUpstream(repo, branch string) (remote, remoteBranch string, err error) {
	branch = strings.TrimSpace(branch)
	if branch == "" || branch == "HEAD" {
		return "", "", fmt.Errorf("detached HEAD (not on a named branch)")
	}

	ctx := context.Background()
	remoteOut, ok, remErr := cmd.RunOptional(ctx, repo, "config", "--get", "branch."+branch+".remote")
	if remErr != nil {
		return "", "", remErr
	}
	if ok {
		remote = strings.TrimSpace(remoteOut)
	}
	if remote != "" {
		mergeOut, mergeOK, mergeErr := cmd.RunOptional(ctx, repo, "config", "--get", "branch."+branch+".merge")
		if mergeErr != nil {
			return "", "", mergeErr
		}
		if mergeOK {
			merge := strings.TrimSpace(mergeOut)
			remoteBranch = strings.TrimPrefix(merge, "refs/heads/")
		}
		if remoteBranch == "" {
			remoteBranch = branch
		}
		return remote, remoteBranch, nil
	}

	if _, originOK, originErr := cmd.RunOptional(ctx, repo, "remote", "get-url", "origin"); originErr != nil || !originOK {
		return "", "", errNoRemoteSync
	}
	return "origin", branch, nil
}

// planMainRemoteSync decides how to bring main onto its upstream tip, and
// returns the commands that express that decision.
//
// The fetch always runs, even for a dry-run: it only moves remote-tracking refs
// and FETCH_HEAD, and it is the only way to learn the real relation between
// main and its upstream. Without it the plan cannot say whether main would be
// rewritten, so a dry-run would promise a land the real run might refuse.
//
// The relation decides whether main is rebuilt at all:
//
//	same / ahead  -> [fetch]                 main already holds the upstream tip
//	behind        -> [fetch, rebase]         rebase is a pure fast-forward here
//	diverged      -> [fetch, rebase]         a try: it is aborted if it conflicts
//
// Rebuilding main is only ever attempted for behind and diverged. A main that
// is ahead of its stale upstream tracking ref is left completely alone: that is
// the case where an unconditional rebase silently flattened an entire local
// history into a replay.
func planMainRemoteSync(mainRepo string) ([]PlannedCommand, error) {
	branch, err := ReadBranch(mainRepo)
	if err != nil {
		return nil, err
	}
	remote, remoteBranch, err := ResolveBranchUpstream(mainRepo, branch)
	if err != nil {
		return nil, err
	}
	upstreamRef := remote + "/" + remoteBranch

	fetch := PlannedCommand{Dir: mainRepo, Args: []string{"fetch", remote, remoteBranch}}
	if _, err := runPlannedCommand(fetch, "main-sync"); err != nil {
		return nil, err
	}

	compare, err := git.CompareBranches(mainRepo, "HEAD", upstreamRef)
	if err != nil {
		return nil, fmt.Errorf("compare main with %s: %w", upstreamRef, err)
	}

	switch compare.Relation {
	case git.BranchRelationSame, git.BranchRelationBIsAncestorOfA:
		// Level with, or ahead of, the upstream: main already carries every
		// commit the remote has. There is nothing to replay.
		return []PlannedCommand{fetch}, nil
	case git.BranchRelationAIsAncestorOfB:
		// Main is strictly behind: replaying its own commits over the upstream
		// tip is a pure fast-forward — no commit of main's is rewritten.
		return []PlannedCommand{fetch, {Dir: mainRepo, Args: []string{"rebase", upstreamRef}}}, nil
	case git.BranchRelationDiverged:
		// Both sides moved. Replaying main onto the upstream is attempted the
		// same way the diverged land path rebases a worktree: a conflict aborts
		// the rebase, so main keeps its commits and its tree.
		return []PlannedCommand{fetch, {Dir: mainRepo, Args: []string{"rebase", upstreamRef}}}, nil
	default:
		return nil, fmt.Errorf("unknown relation between main %q and %s", branch, upstreamRef)
	}
}

// syncRebuildsMain reports whether the plan replays main's own commits. A bare
// fetch only moves remote-tracking refs, so a dirty main is harmless then.
func syncRebuildsMain(cmds []PlannedCommand) bool {
	for _, c := range cmds {
		if len(c.Args) > 0 && c.Args[0] == "rebase" {
			return true
		}
	}
	return false
}
