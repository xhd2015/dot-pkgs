// Package gitp2p compares two checkouts of the same repository that live on
// different machines, without any git credential.
//
// The local side is inspected with plain git commands. The remote side only
// answers "what is your HEAD / branch / dirty count" (a short shell script run
// by the caller's Runner), and the commits needed for the comparison are
// fetched from the remote through the caller's Fetcher - typically git's smart
// HTTP protocol served by the remote agent itself, so no port is opened and
// nothing dials back to the local machine.
package gitp2p

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"github.com/xhd2015/dot-pkgs/go-pkgs/git/status"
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

// Facts is what one side reports about its checkout.
//
// Tree is the working-tree snapshot (see Snapshot): it is present only when the
// caller asked for it, because computing it costs a full `add -A`.
type Facts struct {
	Path   string `json:"path"`
	Head   string `json:"head"`
	Branch string `json:"branch"`
	Dirty  int    `json:"dirty"`

	// HeadTree is HEAD's tree id: comparing it with Tree tells whether the
	// checkout has local edits.
	HeadTree string `json:"head_tree,omitempty"`
	// Tree is the working-tree snapshot tree id (empty when not requested).
	Tree string `json:"tree,omitempty"`
	// LastSyncTree is the tree of the last snapshot this tool applied here
	// (refs/gitp2p/last-sync), which is how a repeated sync recognises its own
	// leftovers as safe to overwrite.
	LastSyncTree string `json:"last_sync_tree,omitempty"`
}

// Runner executes a shell script on the remote machine and returns its stdout.
type Runner interface {
	Output(ctx context.Context, script string) (string, error)
}

// Fetcher brings one commit of a remote repository into a scratch repository so
// the comparison can run locally.
type Fetcher interface {
	// Fetch stores commit sha of the remote repo at remotePath into dstDir
	// (an existing empty git repository).
	Fetch(ctx context.Context, remotePath, sha, dstDir string) error
}

// Options configures Status.
type Options struct {
	Local   string // local checkout path
	Remote  string // remote checkout path (interpreted on the remote host)
	Runner  Runner
	Fetcher Fetcher
	TempDir string // optional; defaults to the OS temp dir
}

// Result is the comparison outcome.
type Result struct {
	Local   Facts `json:"local"`
	Remote  Facts `json:"remote"`
	State   State `json:"state"`
	Ahead   int   `json:"ahead"`
	Behind  int   `json:"behind"`
	Fetched bool  `json:"fetched"`
}

// ProbeLocal reads HEAD, branch and the dirty-path count of a local checkout.
func ProbeLocal(dir string) (Facts, error) {
	f := Facts{Path: dir}
	out, err := gitOutput(dir, "rev-parse", "HEAD")
	if err != nil {
		return f, fmt.Errorf("%s is not a git worktree: %w", dir, err)
	}
	f.Head = strings.TrimSpace(out)

	if out, err := gitOutput(dir, "rev-parse", "--abbrev-ref", "HEAD"); err == nil {
		f.Branch = strings.TrimSpace(out)
	}
	if out, err := gitOutput(dir, "status", "--porcelain"); err == nil {
		f.Dirty = dirtyCount(out)
	}
	return f, nil
}

// RemoteProbeScript is the shell snippet a Runner must execute on the remote
// host for a cheap probe. It prints key=value lines and never touches the
// network.
func RemoteProbeScript(dir string) string {
	q := shellQuote(dir)
	return strings.Join([]string{
		"cd " + q + " || exit 30",
		"echo head=$(" + gitRemote(dir, "rev-parse", "HEAD") + ") || exit 31",
		"echo head_tree=$(" + gitRemote(dir, "rev-parse", "HEAD^{tree}") + ")",
		"echo branch=$(" + gitRemote(dir, "rev-parse", "--abbrev-ref", "HEAD") + " 2>/dev/null)",
		"echo porcelain_begin",
		gitRemote(dir, "status", "--porcelain"),
		"echo porcelain_end",
	}, "\n")
}

// RemoteSnapshotScript is the probe a sync needs: it also computes the working
// tree snapshot and reports the last applied snapshot, using a throwaway index
// so the remote checkout keeps its own index intact.
//
// head_tree is HEAD with the same excludes applied, which is what makes
// "is this checkout modified?" a fair comparison (an unfiltered HEAD tree would
// differ from a filtered snapshot whenever an excluded directory exists).
func RemoteSnapshotScript(dir string, excludes []string) string {
	q := shellQuote(dir)
	lines := []string{
		"cd " + q + " || exit 30",
		"echo head=$(" + gitRemote(dir, "rev-parse", "HEAD") + ") || exit 31",
		"echo branch=$(" + gitRemote(dir, "rev-parse", "--abbrev-ref", "HEAD") + " 2>/dev/null)",
		"echo last_sync_tree=$(" + gitRemote(dir, "rev-parse", "-q", "--verify", "refs/gitp2p/last-sync^{tree}") + " 2>/dev/null)",
		"echo porcelain_begin",
		gitRemote(dir, "status", "--porcelain"),
		"echo porcelain_end",
		"__idx=$(mktemp)",
		"trap 'rm -f \"$__idx\"' EXIT",
		"export GIT_INDEX_FILE=$__idx",
		gitRemote(dir, "read-tree", "HEAD") + " || exit 32",
	}
	for _, e := range normalizeExcludes(excludes) {
		lines = append(lines, "git rm -r -q -f --cached --ignore-unmatch "+shellQuote(e)+" >/dev/null 2>&1")
	}
	lines = append(lines,
		"__ht=$("+gitRemote(dir, "write-tree")+") || exit 33",
		"echo head_tree=$__ht",
		gitRemote(dir, "add", "-A")+" || exit 34",
	)
	// add -A stages the excluded paths again, so the exclusion has to be applied
	// a second time before the worktree tree is written; otherwise every
	// checkout with build output reports those paths as changes.
	for _, e := range normalizeExcludes(excludes) {
		lines = append(lines, "git rm -r -q -f --cached --ignore-unmatch "+shellQuote(e)+" >/dev/null 2>&1")
	}
	lines = append(lines,
		"__t=$("+gitRemote(dir, "write-tree")+") || exit 35",
		"echo tree=$__t",
		// paths counts what a sync would actually transfer, so excluded build
		// output does not inflate the reported dirtiness.
		"echo paths=$("+gitRemote(dir, "diff-tree", "-r", "--no-renames", "--name-only", "$__ht", "$__t")+" | wc -l)",
	)
	return strings.Join(lines, "\n")
}

// gitRemote builds one git command that works on a checkout owned by another
// user (safe.directory must list the exact path handed to git).
func gitRemote(dir string, args ...string) string {
	parts := []string{"git", "-c", shellQuote("safe.directory=" + dir),
		"-c", shellQuote("safe.directory=" + dir + "/.git"), "-C", shellQuote(dir)}
	parts = append(parts, args...)
	return strings.Join(parts, " ")
}

func normalizeExcludes(excludes []string) []string {
	var out []string
	for _, p := range excludes {
		p = strings.TrimSpace(p)
		if p == "" || strings.ContainsAny(p, "'\"\\ \t") {
			continue
		}
		out = append(out, p)
	}
	return out
}

// ParseRemoteFacts reads the output of RemoteProbeScript or
// RemoteSnapshotScript.
func ParseRemoteFacts(path, out string) (Facts, error) {
	f := Facts{Path: path}
	inPorcelain := false
	snapshotPaths := -1
	var porcelain []string
	for _, raw := range strings.Split(out, "\n") {
		line := strings.TrimRight(raw, "\r")
		switch {
		case line == "porcelain_begin":
			inPorcelain = true
		case line == "porcelain_end":
			inPorcelain = false
		case inPorcelain:
			porcelain = append(porcelain, line)
		case strings.HasPrefix(line, "head="):
			f.Head = strings.TrimSpace(strings.TrimPrefix(line, "head="))
		case strings.HasPrefix(line, "head_tree="):
			f.HeadTree = strings.TrimSpace(strings.TrimPrefix(line, "head_tree="))
		case strings.HasPrefix(line, "last_sync_tree="):
			f.LastSyncTree = strings.TrimSpace(strings.TrimPrefix(line, "last_sync_tree="))
		case strings.HasPrefix(line, "tree="):
			f.Tree = strings.TrimSpace(strings.TrimPrefix(line, "tree="))
		case strings.HasPrefix(line, "paths="):
			if n, convErr := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(line, "paths="))); convErr == nil {
				snapshotPaths = n
			}
		case strings.HasPrefix(line, "branch="):
			f.Branch = strings.TrimSpace(strings.TrimPrefix(line, "branch="))
		}
	}
	if f.Head == "" {
		return f, fmt.Errorf("remote probe returned no HEAD (is %s a git worktree?)", path)
	}
	f.Dirty = dirtyCount(strings.Join(porcelain, "\n"))
	if snapshotPaths >= 0 {
		// The snapshot knows which paths are actually in play; porcelain also
		// lists excluded build output, which a sync never touches.
		f.Dirty = snapshotPaths
	}
	return f, nil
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
func Status(ctx context.Context, o Options) (Result, error) {
	var res Result
	if strings.TrimSpace(o.Local) == "" || strings.TrimSpace(o.Remote) == "" {
		return res, fmt.Errorf("gitp2p: Local and Remote are required")
	}
	local, err := ProbeLocal(o.Local)
	if err != nil {
		return res, err
	}
	res.Local = local

	if o.Runner == nil {
		return res, fmt.Errorf("gitp2p: Runner is required")
	}
	out, err := o.Runner.Output(ctx, RemoteProbeScript(o.Remote))
	if err != nil {
		return res, fmt.Errorf("probe remote %s: %w", o.Remote, err)
	}
	remote, err := ParseRemoteFacts(o.Remote, out)
	if err != nil {
		return res, err
	}
	res.Remote = remote

	if local.Head == remote.Head {
		res.State = StateIdentical
		return res, nil
	}
	if o.Fetcher == nil {
		res.State = StateUnknown
		return res, nil
	}

	scratch, cleanup, err := scratchRepo(o.TempDir)
	if err != nil {
		return res, err
	}
	defer cleanup()

	if err := o.Fetcher.Fetch(ctx, o.Remote, remote.Head, scratch); err != nil {
		return res, fmt.Errorf("fetch %s from %s: %w", remote.Head, o.Remote, err)
	}
	// The comparison runs inside scratch, so the local commit has to be there
	// too. That fetch is a plain local path copy: no network, no credential.
	if _, err := gitOutput(scratch, "fetch", "--quiet", o.Local, local.Head); err != nil {
		return res, fmt.Errorf("seed local commit %s: %w", local.Head, err)
	}
	res.Fetched = true
	res.State, res.Ahead, res.Behind, err = Classify(scratch, local.Head, remote.Head)
	return res, err
}

// scratchRepo creates a throwaway repository used only as a fetch target.
func scratchRepo(parent string) (dir string, cleanup func(), err error) {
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

func dirtyCount(porcelain string) int {
	c := status.ParsePorcelain(porcelain)
	return c.Modified + c.Added + c.Deleted + c.Untracked + c.Renamed + c.Copied + c.Unmerged
}

func gitOutput(dir string, args ...string) (string, error) {
	return gitOutputEnv(dir, nil, args...)
}

// gitOutputEnv runs git with extra environment (the snapshot uses a throwaway
// GIT_INDEX_FILE so the checkout's own index is never touched).
func gitOutputEnv(dir string, env map[string]string, args ...string) (string, error) {
	full := append([]string{"-C", dir}, args...)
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

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
