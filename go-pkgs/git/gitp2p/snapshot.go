package gitp2p

import (
	"fmt"
	"os"
	"os/exec"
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
}

// DefaultExcludes are build outputs that are not worth moving between machines.
// Measured on a real repo: excluding them took a transfer from 35 MB to 358 KB.
func DefaultExcludes() []string {
	return []string{".build/", "artifacts/", "node_modules/", "dist/"}
}

// SnapshotOptions configures TakeSnapshot. A nil Excludes means DefaultExcludes;
// an empty, non-nil slice means "exclude nothing".
type SnapshotOptions struct {
	Excludes []string
	MaxPaths int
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

	tree, err := filteredTree(dir, env, "HEAD", o.excludes(), true)
	if err != nil {
		return s, err
	}
	s.Tree = tree

	paths, bytesTotal, err := snapshotChanges(dir, s.Head, s.Tree, o.MaxPaths)
	if err != nil {
		return s, err
	}
	s.Paths = paths
	s.Dirty = len(paths)
	s.Bytes = bytesTotal
	return s, nil
}

// SnapshotTree is the tree id of rev with the same excludes applied, so it can
// be compared against TakeSnapshot(...).Tree: an unfiltered HEAD tree would
// differ from a filtered snapshot whenever an excluded directory exists.
func SnapshotTree(dir, rev string, excludes []string) (string, error) {
	idx, err := os.CreateTemp("", "gitp2p-head-")
	if err != nil {
		return "", fmt.Errorf("gitp2p: temp index: %w", err)
	}
	idxPath := idx.Name()
	_ = idx.Close()
	defer os.Remove(idxPath)
	return filteredTree(dir, map[string]string{"GIT_INDEX_FILE": idxPath}, rev, excludes, false)
}

// filteredTree stages rev (and optionally the working tree), drops the excluded
// paths and returns the resulting tree id.
func filteredTree(dir string, env map[string]string, rev string, excludes []string, withWorktree bool) (string, error) {
	if _, err := gitOutputEnv(dir, env, "read-tree", rev); err != nil {
		return "", fmt.Errorf("gitp2p: read-tree %s: %w", rev, err)
	}
	if withWorktree {
		if _, err := gitOutputEnv(dir, env, "add", "-A"); err != nil {
			return "", fmt.Errorf("gitp2p: stage worktree: %w", err)
		}
	}
	for _, p := range excludes {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		// -f is required once the index differs from the commit. --ignore-unmatch
		// keeps a missing path from failing the whole snapshot.
		_, _ = gitOutputEnv(dir, env, "rm", "-r", "-q", "-f", "--cached", "--ignore-unmatch", p)
	}
	tree, err := gitOutputEnv(dir, env, "write-tree")
	if err != nil {
		return "", fmt.Errorf("gitp2p: write-tree: %w", err)
	}
	return strings.TrimSpace(tree), nil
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
	cmd := exec.Command("git", "-C", dir, "cat-file", "--batch-check")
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
