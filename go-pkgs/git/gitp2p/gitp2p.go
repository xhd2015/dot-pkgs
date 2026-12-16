// Package gitp2p compares (and aligns) two checkouts of the same repository
// that live on different machines, without any git credential.
//
// The local side is inspected with plain git commands. The remote side answers
// over the agent's own authenticated HTTP endpoint: it reports its state as
// JSON (see Facts) and accepts a bundle to apply. Commits travel as git's smart
// HTTP protocol served by the same agent, so no port is opened and nothing
// dials back to the local machine.
package gitp2p

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	gitops "github.com/xhd2015/gitops/git"
)

// State is the relationship between the two HEADs.
type State string

const (
	StateIdentical State = "identical"
	StateAhead     State = "ahead"    // local has commits the remote lacks
	StateBehind    State = "behind"   // remote has commits the local lacks
	StateDiverged  State = "diverged" // both sides moved
	StateUnknown   State = "unknown"  // could not fetch what is needed
)

// Fetcher brings one commit of a remote repository into a scratch repository so
// the comparison can run locally.
type Fetcher interface {
	// Fetch stores commit sha of the remote repo at remotePath into dstDir
	// (an existing empty git repository).
	Fetch(ctx context.Context, remotePath, sha, dstDir string) error
}

// Classify compares two commits inside scratch, which must already hold both.
func Classify(scratch, localHead, remoteHead string) (State, int, int, error) {
	if localHead == "" || remoteHead == "" {
		return StateUnknown, 0, 0, nil
	}
	if localHead == remoteHead {
		return StateIdentical, 0, 0, nil
	}
	res, err := gitops.CompareBranches(scratch, localHead, remoteHead)
	if err != nil {
		// One side is not in the scratch repo: we cannot tell the direction.
		return StateUnknown, 0, 0, nil
	}
	switch res.Relation {
	case gitops.BranchRelationSame:
		return StateIdentical, 0, 0, nil
	case gitops.BranchRelationAIsAncestorOfB:
		// A (local) is an ancestor of B (remote) => remote is ahead.
		return StateBehind, 0, res.CommitsAheadB, nil
	case gitops.BranchRelationBIsAncestorOfA:
		// B (remote) is an ancestor of A (local) => local is ahead.
		return StateAhead, res.CommitsAheadA, 0, nil
	case gitops.BranchRelationDiverged:
		ahead, behind := divergedCounts(scratch, localHead, remoteHead)
		return StateDiverged, ahead, behind, nil
	default:
		return StateUnknown, 0, 0, nil
	}
}

// Status compares the local checkout with the remote one.
// scratchRepo is the repository that receives objects the local checkout does
// not have. When persist is set it survives between runs, so a repeated sync
// fetches only what is new; otherwise it is a throwaway directory next to the
// caller's temporary files.
func scratchRepo(parent, persist string) (dir string, cleanup func(), err error) {
	if persist != "" {
		if err := os.MkdirAll(persist, 0o755); err != nil {
			return "", nil, fmt.Errorf("gitp2p: scratch dir: %w", err)
		}
		if _, statErr := os.Stat(filepath.Join(persist, "HEAD")); statErr == nil {
			return persist, func() {}, nil
		}
		if _, err := gitOutput(persist, "init", "--quiet", "."); err != nil {
			return "", nil, fmt.Errorf("gitp2p: init scratch repo: %w", err)
		}
		return persist, func() {}, nil
	}
	d, err := os.MkdirTemp(parent, "gitp2p-")
	if err != nil {
		return "", nil, fmt.Errorf("gitp2p: temp dir: %w", err)
	}
	cleanup = func() { _ = os.RemoveAll(d) }
	if _, err := gitOutput(d, "init", "--quiet", "."); err != nil {
		cleanup()
		return "", nil, fmt.Errorf("gitp2p: init scratch repo: %w", err)
	}
	return d, cleanup, nil
}

func divergedCounts(scratch, a, b string) (ahead, behind int) {
	if out, err := gitOutput(scratch, "rev-list", "--count", b+".."+a); err == nil {
		ahead, _ = strconv.Atoi(strings.TrimSpace(out))
	}
	if out, err := gitOutput(scratch, "rev-list", "--count", a+".."+b); err == nil {
		behind, _ = strconv.Atoi(strings.TrimSpace(out))
	}
	return ahead, behind
}

// safeDirArgs exempts dir from git's ownership check. Git refuses a repository
// owned by another user ("dubious ownership"), and this bridge runs as root over
// checkouts that belong to the user it serves — reachable from git 2.35 on,
// where safe.directory became mandatory.
func safeDirArgs(dir string) []string {
	if dir == "" {
		return nil
	}
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	return []string{"-c", "safe.directory=" + dir}
}

func gitOutput(dir string, args ...string) (string, error) {
	return gitOutputEnv(dir, nil, args...)
}

// gitOutputTimeout runs git with a deadline, so a stalled command fails instead
// of blocking the caller forever.
func gitOutputTimeout(dir string, timeout time.Duration, args ...string) (string, error) {
	if timeout <= 0 {
		return gitOutput(dir, args...)
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	full := append(append(safeDirArgs(dir), "-C", dir), args...)
	cmd := exec.CommandContext(ctx, "git", full...)
	out, err := cmd.Output()
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return "", fmt.Errorf("timed out after %s", timeout)
		}
		if ee, ok := err.(*exec.ExitError); ok && len(ee.Stderr) > 0 {
			return "", fmt.Errorf("%s", firstLine(string(ee.Stderr)))
		}
		return "", err
	}
	return string(out), nil
}

// gitOutputEnv runs git with extra environment (the snapshot uses a throwaway
// GIT_INDEX_FILE so the checkout's own index is never touched).
func gitOutputEnv(dir string, env map[string]string, args ...string) (string, error) {
	full := append(append(safeDirArgs(dir), "-C", dir), args...)
	cmd := exec.Command("git", full...)
	if len(env) > 0 {
		cmd.Env = os.Environ()
		for k, v := range env {
			cmd.Env = append(cmd.Env, k+"="+v)
		}
	}
	out, err := cmd.Output()
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok && len(ee.Stderr) > 0 {
			return "", fmt.Errorf("%s", firstLine(string(ee.Stderr)))
		}
		return "", err
	}
	return string(out), nil
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return strings.TrimSpace(s[:i])
	}
	return strings.TrimSpace(s)
}
