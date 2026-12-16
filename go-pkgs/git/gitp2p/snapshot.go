package gitp2p

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// Change is one path that differs between a checkout's HEAD and its working
// tree snapshot. Renames are reported as a deletion plus an addition.
type Change struct {
	Path   string `json:"path"`
	Status string `json:"status"` // A, M, D, T
	Blob   string `json:"blob"`   // blob id in the snapshot; empty for deletions
}

// Snapshot is the content-addressed state of a checkout: its HEAD plus every
// uncommitted change (including untracked files), minus excluded paths.
//
// Two checkouts with the same Tree hold byte-identical content, which is why a
// dirty tree on both sides can still be "in sync".
type Snapshot struct {
	Head  string   `json:"head"`
	Tree  string   `json:"tree"`
	Paths []Change `json:"paths"`
	Dirty int      `json:"dirty"`
	Bytes int64    `json:"bytes"`
	// IndexFrom says where the temporary index was seeded from: "checkout" when
	// the checkout's own index was copied (stat cache reused, only changed files
	// hashed), "read-tree" when it started empty and staged everything.
	IndexFrom string `json:"index_from,omitempty"`
	// SkippedExecutables are the executables the snapshot left out: each machine
	// builds its own, so their bytes never travel (see dropExecutables).
	SkippedExecutables []string `json:"skipped_executables,omitempty"`
}

// DefaultExcludes are build outputs that are not worth moving between machines.
// Measured on a real repo: excluding them took a transfer from 35 MB to 358 KB.
func DefaultExcludes() []string {
	return []string{".build/", "artifacts/", "node_modules/", "dist/"}
}

// SnapshotOptions configures TakeSnapshot.
//
// Excludes holds the exclusion entries: paths or directory prefixes, normally
// the effective ignore set (see EffectiveIgnored) plus DefaultExcludes. A nil
// slice means DefaultExcludes; an empty, non-nil slice means "exclude nothing".
//
// IncludeIgnored stages files this checkout ignores. It is set for a forced
// sync, where the client's rules replace the local ones.
type SnapshotOptions struct {
	Excludes       []string
	IncludeIgnored bool
	MaxPaths       int
}

func (o SnapshotOptions) excludes() []string {
	if o.Excludes == nil {
		return DefaultExcludes()
	}
	return o.Excludes
}

// TakeSnapshot computes the snapshot of dir. It never touches the checkout's
// index, refs or working tree: git runs against a throwaway index file.
func TakeSnapshot(dir string, o SnapshotOptions) (Snapshot, error) {
	var s Snapshot
	head, err := gitOutput(dir, "rev-parse", "HEAD")
	if err != nil {
		return s, fmt.Errorf("%s is not a git worktree: %w", dir, err)
	}
	s.Head = strings.TrimSpace(head)

	idx, err := os.CreateTemp("", "gitp2p-index-")
	if err != nil {
		return s, fmt.Errorf("gitp2p: temp index: %w", err)
	}
	idxPath := idx.Name()
	_ = idx.Close()
	defer os.Remove(idxPath)
	env := map[string]string{"GIT_INDEX_FILE": idxPath}

	// Staging from an index without stat information hashes every file in the
	// working tree. A copy of the checkout's own index carries that cache, so
	// `add -A` only hashes what actually changed — unless the index sets a flag
	// that would make it lie (assume-unchanged, skip-worktree), in which case the
	// old, slower path is taken and the result is exactly what it always was.
	seeded := seedIndexFromCheckout(dir, idxPath)
	if seeded {
		// The copy carries the checkout's stat cache. When that cache is stale —
		// every file was written in the same second as the index by a checkout,
		// a rebase or our own apply — git treats every entry as racily clean and
		// re-hashes the whole tree (1.5 s on twenty thousand files instead of
		// 0.2 s). Refreshing first settles the cache.
		_, _ = gitOutputEnv(dir, env, "update-index", "--refresh")
	}
	skipReadTree := seeded
	if seeded {
		s.IndexFrom = "checkout"
	} else {
		s.IndexFrom = "read-tree"
	}

	// Nested checkouts are other worktrees, never content of this one: they stay
	// out of the snapshot in every ignore mode, on both sides, whether or not the
	// repository gitignores them.
	entries := append(normalizeExcludes(o.excludes()), nestedCheckouts(dir)...)
	tree, skipped, err := filteredTree(dir, env, "HEAD", entries, true, o.IncludeIgnored, skipReadTree)
	if err != nil {
		return s, err
	}
	s.Tree = tree
	s.SkippedExecutables = skipped

	paths, bytesTotal, err := snapshotChanges(dir, s.Head, s.Tree, o.MaxPaths)
	if err != nil {
		return s, err
	}
	s.Paths = paths
	s.Dirty = len(paths)
	s.Bytes = bytesTotal
	return s, nil
}

// SnapshotTree is the tree id of rev. Excludes never apply to committed paths,
// so this needs no filtering: it is directly comparable with TakeSnapshot's Tree.
func SnapshotTree(dir, rev string, _ []string) (string, error) {
	return headTree(dir, rev)
}

// untrackedPaths lists every untracked path, ignored ones included: whether an
// ignored file takes part is decided by the exclusion set, not by this checkout.
func untrackedPaths(dir string) ([]string, error) {
	out, err := gitOutput(dir, "ls-files", "-z", "--others")
	if err != nil {
		return nil, fmt.Errorf("gitp2p: list untracked: %w", err)
	}
	var paths []string
	for _, p := range strings.Split(out, "\x00") {
		if p != "" {
			paths = append(paths, p)
		}
	}
	return paths, nil
}

// filteredTree stages rev (and optionally the working tree), removes the staged
// paths covered by the exclusion entries and returns the resulting tree id.
//
// The exclusion is applied to index entries rather than to `ls-files --others`:
// nested repositories show up as gitlinks only once staged, and committed
// content (even inside an excluded directory) must never be dropped.
func filteredTree(dir string, env map[string]string, rev string, entries []string, withWorktree, includeIgnored, seeded bool) (string, []string, error) {
	if !seeded {
		if _, err := gitOutputEnv(dir, env, "read-tree", rev); err != nil {
			return "", nil, fmt.Errorf("gitp2p: read-tree %s: %w", rev, err)
		}
	}
	if withWorktree {
		// Stage what git would stage by itself: tracked changes and untracked
		// files that are not ignored.
		if _, err := gitOutputEnv(dir, env, "add", "-A"); err != nil {
			return "", nil, fmt.Errorf("gitp2p: stage worktree: %w", err)
		}
		if includeIgnored {
			// A forced sync replaces this checkout's ignore rules with the other
			// side's, so files ignored here but not excluded by the shared set have
			// to be staged too. Only those: `add -A --force` would hash every
			// ignored file (node_modules and friends) and drop it again a moment
			// later, which reads as a hang on a large tree.
			if err := stageIgnoredNotExcluded(dir, env, entries); err != nil {
				return "", nil, err
			}
		}
	}
	drop, err := stagedDrop(dir, env, rev, normalizeExcludes(entries))
	if err != nil {
		return "", nil, err
	}
	if len(drop) > 0 {
		// --force-remove takes NUL-separated paths on stdin, which keeps spaces
		// and newlines in file names intact.
		input := strings.Join(drop, "\x00") + "\x00"
		if _, err := gitInputEnv(dir, env, input, "update-index", "-z", "--force-remove", "--stdin"); err != nil {
			return "", nil, fmt.Errorf("gitp2p: drop excluded paths: %w", err)
		}
	}
	tree, err := gitOutputEnv(dir, env, "write-tree")
	if err != nil {
		return "", nil, fmt.Errorf("gitp2p: write-tree: %w", err)
	}
	tree = strings.TrimSpace(tree)
	// An executable is built on each machine; its bytes never travel, force or
	// not. Take it out of the staged tree and write the tree again.
	skipped, err := dropExecutables(dir, env, rev, tree)
	if err != nil {
		return "", nil, err
	}
	if len(skipped) > 0 {
		if tree, err = gitOutputEnv(dir, env, "write-tree"); err != nil {
			return "", nil, fmt.Errorf("gitp2p: write-tree: %w", err)
		}
		tree = strings.TrimSpace(tree)
	}
	// Symlinks travel as symlinks, with a relative target: an absolute one names
	// a path that does not exist on the other machine.
	if tree, err = relativizeSymlinks(dir, env, tree); err != nil {
		return "", nil, err
	}
	return tree, skipped, nil
}

// seedIndexFromCheckout copies the checkout's own index over the temporary one,
// so the staging that follows reuses its stat cache. It reports false — and the
// caller falls back to staging from the tree — when the index cannot be read or
// carries flags that would make it skip a change in the working tree:
// assume-unchanged (lower case in ls-files -v) and skip-worktree (S, sparse
// checkouts), which the old path implicitly cleared by rebuilding from HEAD.
func seedIndexFromCheckout(dir, dst string) bool {
	out, err := gitOutput(dir, "ls-files", "-v")
	if err != nil {
		return false
	}
	for _, line := range strings.Split(out, "\n") {
		if line == "" {
			continue
		}
		if !strings.HasPrefix(line, "H ") {
			return false
		}
	}
	real, err := gitOutput(dir, "rev-parse", "--git-path", "index")
	if err != nil {
		return false
	}
	src := strings.TrimSpace(real)
	if src == "" {
		return false
	}
	if !filepath.IsAbs(src) {
		src = filepath.Join(dir, src)
	}
	info, err := os.Stat(src)
	if err != nil {
		return false // no index yet: nothing to seed from
	}
	in, err := os.Open(src)
	if err != nil {
		return false
	}
	defer in.Close()
	f, err := os.OpenFile(dst, os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return false
	}
	_, copyErr := io.Copy(f, in)
	closeErr := f.Close()
	if copyErr != nil || closeErr != nil {
		return false
	}
	// Give the copy the original's timestamp. Git decides whether an entry is
	// "racily clean" by comparing its mtime with the index file's own mtime; a
	// fresh timestamp would make every entry look settled and hide a file changed
	// in the same second as the index was written (same size, same mtime).
	_ = os.Chtimes(dst, info.ModTime(), info.ModTime())
	return true
}

// stageIgnoredNotExcluded adds the ignored files the shared exclusion set does
// not exclude. It is the narrow version of `git add -A --force`: the same tree,
// without hashing everything the repository ignores.
func stageIgnoredNotExcluded(dir string, env map[string]string, entries []string) error {
	ignored, err := Ignored(dir)
	if err != nil {
		return fmt.Errorf("gitp2p: list ignored: %w", err)
	}
	norm := normalizeExcludes(entries)
	var add []string
	for _, p := range ignored {
		if matchesE(p, norm) {
			continue
		}
		// An executable ignored here would be dropped from the tree anyway; not
		// staging it avoids hashing a hundred-megabyte build first.
		if isExecutable(dir, p) {
			continue
		}
		add = append(add, p)
	}
	const chunk = 200
	for i := 0; i < len(add); i += chunk {
		end := i + chunk
		if end > len(add) {
			end = len(add)
		}
		// --ignore-errors lets a nested repository without commits be skipped
		// instead of aborting the whole snapshot.
		args := append([]string{"add", "--force", "--ignore-errors", "--"}, add[i:end]...)
		if _, err := gitOutputEnv(dir, env, args...); err != nil {
			return fmt.Errorf("gitp2p: stage ignored paths: %w", err)
		}
	}
	return nil
}

// stagedDrop lists the staged paths covered by an exclusion entry that are not
// part of rev's tree: those are exactly the untracked additions to leave out.
func stagedDrop(dir string, env map[string]string, rev string, entries []string) ([]string, error) {
	if len(entries) == 0 {
		return nil, nil
	}
	head, err := treeEntries(dir, rev)
	if err != nil {
		return nil, err
	}
	out, err := gitOutputEnv(dir, env, "ls-files", "-z", "--cached")
	if err != nil {
		return nil, fmt.Errorf("gitp2p: list index: %w", err)
	}
	var drop []string
	for _, p := range strings.Split(out, "\x00") {
		if p == "" {
			continue
		}
		if _, tracked := head[p]; tracked {
			continue
		}
		if matchesE(p, entries) {
			drop = append(drop, p)
		}
	}
	return drop, nil
}

// treeEntries lists the file paths of a commit-ish.
func treeEntries(dir, rev string) (map[string]struct{}, error) {
	out, err := gitOutput(dir, "ls-tree", "-r", "-z", "--name-only", rev)
	if err != nil {
		return nil, fmt.Errorf("gitp2p: list %s: %w", rev, err)
	}
	paths := map[string]struct{}{}
	for _, p := range strings.Split(out, "\x00") {
		if p != "" {
			paths[p] = struct{}{}
		}
	}
	return paths, nil
}

// gitInputEnv runs git with the given stdin and extra environment.
func gitInputEnv(dir string, env map[string]string, input string, args ...string) (string, error) {
	full := append(append(safeDirArgs(dir), "-C", dir), args...)
	cmd := exec.Command("git", full...)
	if len(env) > 0 {
		cmd.Env = os.Environ()
		for k, v := range env {
			cmd.Env = append(cmd.Env, k+"="+v)
		}
	}
	cmd.Stdin = strings.NewReader(input)
	out, err := cmd.Output()
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok && len(ee.Stderr) > 0 {
			return "", fmt.Errorf("%s", firstLine(string(ee.Stderr)))
		}
		return "", err
	}
	return string(out), nil
}

// headTree is the tree id of a commit, used to tell "modified" from "untouched".
func headTree(dir, rev string) (string, error) {
	out, err := gitOutput(dir, "rev-parse", rev+"^{tree}")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

// snapshotChanges lists what differs between head and tree, plus the total size
// of the blobs a transfer would need.
func snapshotChanges(dir, head, tree string, maxPaths int) ([]Change, int64, error) {
	out, err := gitOutput(dir, "diff-tree", "-r", "--no-renames", "--raw", "-z", head, tree)
	if err != nil {
		return nil, 0, fmt.Errorf("gitp2p: diff-tree: %w", err)
	}
	fields := strings.Split(out, "\x00")
	var changes []Change
	var newBlobs []string
	for i := 0; i+1 < len(fields); i += 2 {
		meta := strings.TrimPrefix(strings.TrimSpace(fields[i]), ":")
		path := fields[i+1]
		if meta == "" || path == "" {
			continue
		}
		parts := strings.Fields(meta)
		if len(parts) < 5 {
			continue
		}
		c := Change{Path: path, Blob: parts[3], Status: parts[4]}
		if c.Status == "D" {
			c.Blob = ""
		} else {
			newBlobs = append(newBlobs, c.Blob)
		}
		changes = append(changes, c)
	}
	if maxPaths > 0 && len(changes) > maxPaths {
		changes = changes[:maxPaths]
	}
	return changes, blobBytes(dir, newBlobs), nil
}

// blobBytes sums the size of the given blobs (best effort: 0 on failure).
func blobBytes(dir string, blobs []string) int64 {
	if len(blobs) == 0 {
		return 0
	}
	cmd := exec.Command("git", append(safeDirArgs(dir), "-C", dir, "cat-file", "--batch-check")...)
	cmd.Stdin = strings.NewReader(strings.Join(blobs, "\n") + "\n")
	out, err := cmd.Output()
	if err != nil {
		return 0
	}
	var total int64
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		parts := strings.Fields(line)
		if len(parts) != 3 || parts[1] != "blob" {
			continue
		}
		if n, err := strconv.ParseInt(parts[2], 10, 64); err == nil {
			total += n
		}
	}
	return total
}
