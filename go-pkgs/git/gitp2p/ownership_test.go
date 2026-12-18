package gitp2p

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// TestAppliedOwnershipPaths: the hand-back set is the client's changes plus the
// remote-dirty paths a forced apply rewrote back to the committed content — the
// second kind is what used to stay root-owned, because it never appears in the
// HEAD↔snapshot diff the changes come from.
func TestAppliedOwnershipPaths(t *testing.T) {
	changes := []Change{{Path: "mod.txt"}, {Path: "vendor/x/src"}}
	discarded := &Discarded{Paths: []string{"vendor/x/src", "vendor/y/server/src", "gone.txt"}}

	got := appliedOwnershipPaths(changes, discarded)
	paths := make([]string, 0, len(got))
	for _, c := range got {
		paths = append(paths, c.Path)
	}
	if want := "mod.txt,vendor/x/src,vendor/y/server/src,gone.txt"; strings.Join(paths, ",") != want {
		t.Fatalf("paths = %v, want %s", paths, want)
	}

	// Nothing discarded, or no changes at all: the input passes through.
	if got := appliedOwnershipPaths(changes, nil); len(got) != len(changes) {
		t.Fatalf("nil discarded changed the set: %v", got)
	}
	if got := appliedOwnershipPaths(nil, discarded); len(got) != 3 {
		t.Fatalf("with no client changes the discarded paths must still be handed back: %v", got)
	}
}

// TestForceApplyHandsBackDiscardedPathOwnership: a path that exists only on the
// remote (dirty there, unmodified locally) is rewritten by read-tree as the
// server's user; it must end up owned by the checkout's user, like the client's
// own edits. Needs root to observe ownership change.
func TestForceApplyHandsBackDiscardedPathOwnership(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("chown needs root to change ownership")
	}
	local, remote := pair(t)
	writeFile(t, local, "mod.txt", "local edit\n")          // the client's change
	writeFile(t, remote, "pod-only.txt", "edited on pod\n") // remote dirty, not in the client's diff

	up := &dirUploader{dir: remote}
	opts := forceOpts(local, remote, up)
	opts.User = "nobody"
	res, err := Sync(context.Background(), opts)
	if err != nil {
		t.Fatalf("forced sync: %v", err)
	}
	if res.Applied == nil || res.Applied.Discarded == nil || len(res.Applied.Discarded.Paths) == 0 {
		t.Fatalf("fixture should have discarded a remote-dirty path: %+v", res.Applied)
	}

	notRoot := func(rel string) bool {
		t.Helper()
		fi, err := os.Stat(filepath.Join(remote, rel))
		if err != nil {
			t.Fatalf("%s: %v", rel, err)
		}
		st, ok := fi.Sys().(*syscall.Stat_t)
		if !ok {
			t.Skip("no stat_t on this platform")
		}
		return st.Uid != 0
	}
	// The client's edit, the remote-dirty path the force path rewrote, and the
	// owner record (written before the hand-back, so the chown covers it).
	for _, rel := range []string{"mod.txt", "pod-only.txt", ".git/gitp2p.json", ".git"} {
		if !notRoot(rel) {
			t.Fatalf("%s is still owned by root after a forced apply", rel)
		}
	}
}

// TestForceCommitOnlyBackupHasNoWorktree: a diverged history (commits to protect,
// nothing dirty) is backed up by a branch alone — no snapshot, no /tmp worktree.
func TestForceCommitOnlyBackupHasNoWorktree(t *testing.T) {
	local, remote := pair(t)
	commit(t, local, "local only")
	commit(t, remote, "remote only")

	up := &dirUploader{dir: remote}
	res, err := Sync(context.Background(), forceOpts(local, remote, up))
	if err != nil {
		t.Fatalf("diverged forced sync: %v", err)
	}
	backup := res.Applied.Backup
	if backup == nil {
		t.Fatal("no backup")
	}
	if backup.Snapshot != "" || backup.Path != "" {
		t.Fatalf("commit-only discard took a working-tree snapshot: %+v", backup)
	}
	if backup.Commits != 1 {
		t.Fatalf("commits = %d, want 1", backup.Commits)
	}
	if out := gitT(t, remote, "worktree", "list", "--porcelain"); strings.Contains(out, "gitp2p-backup") {
		t.Fatalf("a backup worktree was registered for a commit-only discard:\n%s", out)
	}
	if !containsStep(up.steps, "backup-branch") || containsStep(up.steps, "backup") {
		t.Fatalf("steps = %v, want backup-branch and no backup", up.steps)
	}
	_, _ = gitOutput(remote, "branch", "-D", backup.Branch)
}

// TestForceBackupExcludesIgnoredBuildOutput: the working-tree backup keeps the
// dirty tracked files and leaves out build output the sync's ignore set covers —
// hashing a node_modules tree is what made a forced sync take minutes.
func TestForceBackupExcludesIgnoredBuildOutput(t *testing.T) {
	local, remote := pair(t)
	writeFile(t, local, "mod.txt", "local\n")
	writeFile(t, remote, "mod.txt", "remote\n")
	writeFile(t, remote, "node_modules/pkg/index.js", "build output\n")
	writeFile(t, remote, "node_modules/pkg/package.json", "{}\n")

	up := &dirUploader{dir: remote}
	res, err := Sync(context.Background(), forceOpts(local, remote, up))
	if err != nil {
		t.Fatalf("forced sync: %v", err)
	}
	backup := res.Applied.Backup
	if backup == nil || backup.Path == "" {
		t.Fatalf("a dirty remote needs a worktree backup: %+v", backup)
	}
	defer func() {
		_, _ = gitOutput(remote, "worktree", "remove", "--force", backup.Path)
		_, _ = gitOutput(remote, "branch", "-D", backup.Branch)
	}()
	tree := gitT(t, remote, "ls-tree", "-r", "--name-only", backup.Branch)
	if strings.Contains(tree, "node_modules") {
		t.Fatalf("the backup recorded ignored build output:\n%s", tree)
	}
	if !strings.Contains(tree, "mod.txt") {
		t.Fatalf("the backup is missing the dirty tracked file:\n%s", tree)
	}
	// Ignored output is not deleted by a forced sync either.
	if _, err := os.Stat(filepath.Join(remote, "node_modules/pkg/index.js")); err != nil {
		t.Fatalf("ignored build output was removed: %v", err)
	}
}

// TestSyncTimingsIncludeFetchAndSnapshot: a diverged sync breaks down into the
// fetch of the remote head and the snapshot commit, so a slow one can be read
// instead of guessed at.
func TestSyncTimingsIncludeFetchAndSnapshot(t *testing.T) {
	local, remote := pair(t)
	commit(t, local, "local only")
	commit(t, remote, "remote only")

	up := &dirUploader{dir: remote}
	res, err := Sync(context.Background(), forceOpts(local, remote, up))
	if err != nil {
		t.Fatalf("diverged forced sync: %v", err)
	}
	seen := map[string]bool{}
	for _, tm := range res.Timings {
		seen[tm.Stage] = true
	}
	for _, want := range []string{"fetch", "snapshot", "bundle", "apply"} {
		if !seen[want] {
			t.Fatalf("missing stage %q in %v", want, res.Timings)
		}
	}
}

func containsStep(steps []string, want string) bool {
	for _, s := range steps {
		if s == want {
			return true
		}
	}
	return false
}
