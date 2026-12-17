package gitp2p

import (
	"fmt"
	"os"
	userpkg "os/user"
	"strings"
)

// FactsRequest is what a client sends when it asks a checkout for its state.
//
// Ignored is the client's own ignore set, which the server needs to build the
// effective set (see EffectiveIgnored); Mode decides whether the server's rules
// also count; Excludes carries the explicit list (defaults plus --exclude).
type FactsRequest struct {
	// Ignored lists the client's ignored paths.
	Ignored []string `json:"ignored,omitempty"`
	// Mode is "union" (both sides' rules) or "local" (client's rules only).
	Mode IgnoreMode `json:"mode,omitempty"`
	// Excludes are the explicit exclusion entries.
	Excludes []string `json:"excludes,omitempty"`
	// User, when set, expands a leading "~" in the repository path to that
	// user's home directory.
	User string `json:"user,omitempty"`
}

// Facts is one checkout's state, as reported by either side.
type Facts struct {
	Path string `json:"path"`
	// State is "repo" for a checkout, or "missing" / "empty" / "not-a-repo"
	// when the path is not one yet. A sync initialises the first two when forced.
	State  string `json:"state"`
	Head   string `json:"head"`
	Branch string `json:"branch"`

	// HeadTree is HEAD's tree id.
	HeadTree string `json:"head_tree,omitempty"`
	// Tree is the working-tree snapshot tree (see Snapshot).
	Tree string `json:"tree,omitempty"`
	// LastAppliedTree is the tree of the last snapshot applied here. The name is
	// neutral on purpose: the field travels in machine-readable output, where the
	// caller's own verb (mirror) is the one that should be read.
	LastAppliedTree string `json:"last_applied_tree,omitempty"`
	// Dirty counts the paths a sync would look at.
	Dirty int `json:"dirty"`
	// SkippedExecutables are the executable binaries left out of the snapshot:
	// each machine builds its own, so their bytes never travel.
	SkippedExecutables []string `json:"skipped_executables,omitempty"`
	// Changes lists those paths.
	Changes []Change `json:"changes,omitempty"`
	// Ignored is this checkout's own ignore set.
	Ignored []string `json:"ignored,omitempty"`
	// EffectiveIgnored is the exclusion set both sides must use; the server
	// computes it and the client mirrors it, so the two trees stay comparable.
	EffectiveIgnored []string `json:"effective_ignored,omitempty"`

	// Mapping is the checkout this worktree belongs to, when one was recorded.
	// Nil means unclaimed: the next sync records its own source.
	Mapping *Owner `json:"mapping,omitempty"`
	// GitDir is this checkout's git directory (per worktree), the place the
	// mapping record lives.
	GitDir string `json:"git_dir,omitempty"`
}

// LocalFacts reports the client-side checkout. excluded is the effective
// exclusion set, includeIgnored mirrors the sync mode (true when forced).
func LocalFacts(dir string, excluded []string, includeIgnored bool) (Facts, error) {
	snap, err := TakeSnapshot(dir, SnapshotOptions{Excludes: excluded, IncludeIgnored: includeIgnored})
	if err != nil {
		return Facts{}, err
	}
	f := Facts{
		Path: dir, State: StatePathRepo, Head: snap.Head, Tree: snap.Tree,
		Dirty: snap.Dirty, Changes: snap.Paths, SkippedExecutables: snap.SkippedExecutables,
	}
	if out, err := gitOutput(dir, "rev-parse", "--abbrev-ref", "HEAD"); err == nil {
		f.Branch = strings.TrimSpace(out)
	}
	if v, err := headTree(dir, "HEAD"); err == nil {
		f.HeadTree = v
	}
	return f, nil
}

// ServerFacts computes one checkout's state from an incoming request: it merges
// its own ignore set with the client's according to the requested mode, takes
// the snapshot with that exact set and reports everything the client needs.
func ServerFacts(dir string, req FactsRequest) (Facts, error) {
	gitDir, _ := AbsGitDir(dir)
	ignored, err := Ignored(dir)
	if err != nil {
		return Facts{}, err
	}
	explicit := req.Excludes
	if explicit == nil {
		// A caller that sends nothing still gets the built-in exclusions.
		explicit = DefaultExcludes()
	}
	excluded := EffectiveIgnored(req.Mode, req.Ignored, ignored, explicit)
	includeIgnored := req.Mode == IgnoreLocal
	facts, err := LocalFacts(dir, excluded, includeIgnored)
	if err != nil {
		return Facts{}, err
	}
	facts.Ignored = ignored
	facts.EffectiveIgnored = excluded
	facts.GitDir = gitDir
	facts.Mapping = ReadOwner(gitDir)
	if out, err := gitOutput(dir, "rev-parse", "-q", "--verify", "refs/gitp2p/last-sync^{tree}"); err == nil {
		facts.LastAppliedTree = strings.TrimSpace(out)
	}
	return facts, nil
}

// PathState reports whether path is a checkout, missing, empty or something else.
func PathState(path string) string {
	fi, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return StatePathMissing
		}
		return StatePathNotEmpty
	}
	if !fi.IsDir() {
		return StatePathNotEmpty
	}
	if isCheckout(path) {
		return StatePathRepo
	}
	entries, err := os.ReadDir(path)
	if err == nil && len(entries) == 0 {
		return StatePathEmpty
	}
	return StatePathNotEmpty
}

// ExpandUser resolves a leading "~" in path against user's home directory. An
// empty user (or a failed lookup) falls back to the process home.
func ExpandUser(path, user string) (string, error) {
	if !strings.HasPrefix(path, "~") {
		return path, nil
	}
	home, err := homeDir(user)
	if err != nil {
		return "", err
	}
	rest := strings.TrimPrefix(path, "~")
	if rest != "" && !strings.HasPrefix(rest, "/") {
		return "", fmt.Errorf("%q is not a valid home-relative path", path)
	}
	return home + rest, nil
}

func homeDir(user string) (string, error) {
	if user == "" {
		return os.UserHomeDir()
	}
	if h, err := lookupUserHome(user); err == nil {
		return h, nil
	}
	return "", fmt.Errorf("unknown user %q", user)
}

// lookupUserHome resolves a system user's home directory.
func lookupUserHome(user string) (string, error) {
	u, err := userpkg.Lookup(user)
	if err != nil {
		return "", err
	}
	return u.HomeDir, nil
}
