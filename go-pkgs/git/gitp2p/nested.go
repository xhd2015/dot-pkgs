package gitp2p

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Nesting: one mirrored checkout can contain another (a workspace repository
// whose dependencies are separate checkouts, `$HOME/Projects/ai/external/ai-critic`).
// The parent is created first when it can be, but a child may already be there —
// and `git worktree add` refuses a directory that has anything in it. So creating
// a parent over existing children goes: check the parent out beside them, move the
// directory aside, let git move the worktree into place, then move the children
// back in. Nothing needs repairing: a child's git directory keeps naming its
// final path, so putting it back restores it.

// skipInScan keeps the scan away from trees that hold no checkout of ours and
// can be very large.
var skipInScan = map[string]bool{
	"node_modules": true, "vendor": true, ".build": true,
	"dist": true, "artifacts": true,
}

const (
	nestNewPrefix = ".gitp2p-new-"
	nestOldSuffix = ".gitp2p-old-"
	// NestScanDepth bounds how far a nested checkout is looked for. Four levels
	// covers a workspace whose dependencies sit a couple of directories deep
	// (`external/<name>`, `projects/<name>/<sub>`) without walking everything.
	NestScanDepth = 4
)

// nestedCheckouts is NestedCheckouts at the standard depth.
func nestedCheckouts(dir string) []string {
	return NestedCheckouts(dir, NestScanDepth)
}

// NestedCheckouts lists the git checkouts below dir, relative to it with a
// trailing slash, in lexical order. A checkout is a directory holding .git
// (a clone or a worktree); its contents are not searched further.
func NestedCheckouts(dir string, depth int) []string {
	if depth <= 0 {
		depth = NestScanDepth
	}
	maxDepth := depth
	var out []string
	var walk func(abs, rel string, depth int)
	walk = func(abs, rel string, depth int) {
		entries, err := os.ReadDir(abs)
		if err != nil {
			return
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			name := e.Name()
			if skipInScan[name] {
				continue
			}
			childAbs := filepath.Join(abs, name)
			childRel := name
			if rel != "" {
				childRel = rel + "/" + name
			}
			if _, err := os.Stat(filepath.Join(childAbs, ".git")); err == nil {
				out = append(out, childRel+"/")
				continue
			}
			if depth < maxDepth {
				walk(childAbs, childRel, depth+1)
			}
		}
	}
	walk(dir, "", 1)
	sort.Strings(out)
	return out
}

// A tracked gitlink (a submodule) is real content and stays in the plan; an
// untracked checkout inside this one is another worktree and must not travel as
// files of this repository.
// UntrackedNestedCheckouts is UntrackedNestedCheckouts at the standard depth.
func untrackedNestedCheckouts(dir string) []string {
	return UntrackedNestedCheckouts(dir, NestScanDepth)
}

// UntrackedNestedCheckouts lists the nested checkouts dir's repository does not
// track: another checkout inside this one, not content of it.
func UntrackedNestedCheckouts(dir string, depth int) []string {
	var out []string
	for _, rel := range NestedCheckouts(dir, depth) {
		p := strings.TrimSuffix(rel, "/")
		if out2, err := gitOutput(dir, "ls-files", "--cached", "--", p); err == nil && strings.TrimSpace(out2) != "" {
			continue // tracked: a gitlink
		}
		out = append(out, rel)
	}
	return out
}

// nestable reports whether dir holds nothing but nested checkouts: their
// directories, their .git entries, and the parent directories that lead to them.
// Anything else is the user's own data and must not be moved or merged into.
func nestable(dir string) bool {
	nested := nestedCheckouts(dir)
	if len(nested) == 0 {
		return false
	}
	outside := false
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		rel, relErr := filepath.Rel(dir, p)
		if relErr != nil {
			outside = true
			return filepath.SkipAll
		}
		rel = filepath.ToSlash(rel)
		for _, n := range nested {
			if strings.HasPrefix(rel, n) {
				return nil
			}
		}
		outside = true
		return filepath.SkipAll
	})
	return !outside
}

// randomTag returns a short hex tag for the temporary directories.
func randomTag() string {
	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		return "tmp"
	}
	return hex.EncodeToString(b)
}

// nestPaths picks the two temporary directories for one nesting operation and
// checks they cannot overlap: the new worktree is checked out beside the target,
// and the target itself is moved aside under its own name. Merging the children
// back afterwards must not touch either temporary path.
func nestPaths(target string) (tmpNew, oldDir string, err error) {
	dir := filepath.Dir(target)
	base := filepath.Base(target)
	for i := 0; i < 8; i++ {
		tag := randomTag()
		tmpNew = filepath.Join(dir, nestNewPrefix+tag)
		oldDir = filepath.Join(dir, base+nestOldSuffix+tag)
		if !overlaps(tmpNew, oldDir) && !overlaps(tmpNew, target) && !overlaps(oldDir, target) {
			return tmpNew, oldDir, nil
		}
	}
	return "", "", fmt.Errorf("gitp2p: cannot pick two temporary directories for %s", target)
}

// overlaps reports whether either path is the other or contains the other.
func overlaps(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if a == b {
		return true
	}
	return within(b, a) || within(a, b)
}

func within(child, parent string) bool {
	rel, err := filepath.Rel(parent, child)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// createNestedWorktree makes target a worktree of cacheDir when target already
// holds nested checkouts: check the parent out beside them, move the directory
// aside, let git move the worktree into place, then move the children back in.
func createNestedWorktree(cacheDir, target, commit, branch string) (InitResult, error) {
	res := InitResult{Path: target}
	tmpNew, oldDir, err := nestPaths(target)
	if err != nil {
		return res, err
	}

	if err := addWorktreeAt(cacheDir, tmpNew, commit, branch, &res); err != nil {
		return res, err
	}
	if err := os.Rename(target, oldDir); err != nil {
		_ = removeWorktree(cacheDir, tmpNew)
		return res, fmt.Errorf("gitp2p: move %s aside: %w", target, err)
	}
	if out, moveErr := gitOutput(cacheDir, "worktree", "move", tmpNew, target); moveErr != nil {
		// Put the directory back before reporting, so nothing is left in halves.
		_ = os.Rename(oldDir, target)
		_ = removeWorktree(cacheDir, tmpNew)
		return res, fmt.Errorf("gitp2p: move worktree into %s: %v: %s", target, moveErr, strings.TrimSpace(out))
	}
	children := nestedCheckouts(oldDir)
	for _, rel := range children {
		dst := filepath.Join(target, filepath.FromSlash(strings.TrimSuffix(rel, "/")))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return res, err
		}
		if err := os.Rename(filepath.Join(oldDir, filepath.FromSlash(strings.TrimSuffix(rel, "/"))), dst); err != nil {
			return res, fmt.Errorf("gitp2p: move nested checkout %s back: %w", rel, err)
		}
	}
	// Every file lived inside a child, so what is left is empty directories.
	if err := os.RemoveAll(oldDir); err != nil {
		return res, err
	}
	res.Created = true
	return res, nil
}

// addWorktreeAt checks a worktree out at path, falling back to a detached one
// when the branch is already checked out elsewhere in the cache.
func addWorktreeAt(cacheDir, path, commit, branch string, res *InitResult) error {
	args := []string{"-C", cacheDir, "worktree", "add", "--quiet"}
	if branch != "" {
		args = append(args, "-B", branch, path, commit)
	} else {
		args = append(args, "--detach", path, commit)
	}
	if out, err := gitOutput(cacheDir, args[1:]...); err == nil {
		_ = out
		refreshWorktreeIndex(path)
		return nil
	}
	if out2, err2 := gitOutput(cacheDir, "worktree", "add", "--quiet", "--detach", path, commit); err2 != nil {
		return fmt.Errorf("gitp2p: worktree add %s: %v / %s", path, err2, strings.TrimSpace(out2))
	}
	res.Detached = true
	res.Branch = ""
	res.Warning = fmt.Sprintf("branch %q is already checked out elsewhere in %s; created a detached worktree", branch, cacheDir)
	refreshWorktreeIndex(path)
	return nil
}

// refreshWorktreeIndex settles a freshly checked-out worktree's index, so the
// snapshot the caller asks for next is a stat-only pass instead of re-hashing
// every file. Best effort: an index git will not refresh is only slower.
func refreshWorktreeIndex(path string) {
	_, _ = gitOutput(path, "update-index", "--refresh")
}

// removeWorktree drops a worktree the operation no longer needs.
func removeWorktree(cacheDir, path string) error {
	if _, err := gitOutput(cacheDir, "worktree", "remove", "--force", path); err != nil {
		return os.RemoveAll(path)
	}
	return nil
}

// RecoverNested finishes a nesting operation that was interrupted: checkouts left
// in a ".gitp2p-old-*" sibling are moved back into target, and a leftover
// ".gitp2p-new-*" worktree is removed. It returns what it moved, for a notice.
func RecoverNested(target string) []string {
	dir := filepath.Dir(target)
	base := filepath.Base(target)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var restored []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		switch {
		case strings.HasPrefix(name, base+nestOldSuffix):
			oldDir := filepath.Join(dir, name)
			for _, rel := range nestedCheckouts(oldDir) {
				src := filepath.Join(oldDir, filepath.FromSlash(strings.TrimSuffix(rel, "/")))
				dst := filepath.Join(target, filepath.FromSlash(strings.TrimSuffix(rel, "/")))
				if _, err := os.Stat(dst); err == nil {
					continue // already back
				}
				if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
					continue
				}
				if err := os.Rename(src, dst); err == nil {
					restored = append(restored, rel)
				}
			}
			_ = os.RemoveAll(oldDir)
		case strings.HasPrefix(name, nestNewPrefix):
			// A checked-out parent that never made it into place: drop it.
			_ = os.RemoveAll(filepath.Join(dir, name))
		}
	}
	sort.Strings(restored)
	return restored
}
