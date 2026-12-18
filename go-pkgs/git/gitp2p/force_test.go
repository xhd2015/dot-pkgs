package gitp2p

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// forceOpts is syncOpts with Force enabled.
func forceOpts(local, remote string, up *dirUploader) SyncOptions {
	o := syncOpts(local, remote, up)
	o.Force = true
	return o
}

// TestForceReplacesRemoteEditsAndBacksUp is the core promise of the forced path:
// the remote ends up identical to the local checkout, and its previous state is
// recoverable from the backup.
func TestForceReplacesRemoteEditsAndBacksUp(t *testing.T) {
	local, remote := pair(t)
	writeFile(t, local, "mod.txt", "local version\n")
	writeFile(t, local, "local-add.txt", "from the client\n")

	// Work that exists only on the remote, plus an untracked file.
	writeFile(t, remote, "mod.txt", "remote version\n")
	writeFile(t, remote, "remote-scratch.txt", "scratch\n")
	beforeStatus := statusPorcelain(t, remote)

	up := &dirUploader{dir: remote}
	res, err := Sync(context.Background(), forceOpts(local, remote, up))
	if err != nil {
		t.Fatalf("forced sync: %v", err)
	}
	if res.Applied == nil || res.Applied.Backup == nil {
		t.Fatalf("no backup was reported: %+v", res.Applied)
	}
	backup := res.Applied.Backup

	// 1. The remote now matches the local checkout.
	content, err := os.ReadFile(filepath.Join(remote, "mod.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != "local version\n" {
		t.Fatalf("remote mod.txt = %q, want the local version", content)
	}
	if got, want := statusPorcelain(t, remote), statusPorcelain(t, local); got != want {
		t.Fatalf("remote status:\n%s\nwant:\n%s", got, want)
	}
	// 2. The remote-only untracked file is gone (force cleans it).
	if _, err := os.Stat(filepath.Join(remote, "remote-scratch.txt")); err == nil {
		t.Fatal("force should have removed the remote-only untracked file")
	}

	// 3. The backup holds exactly the pre-sync state. Its worktree is registered
	// without a checkout, so the content is read from the branch.
	if got := strings.TrimSpace(gitT(t, remote, "show", backup.Branch+":mod.txt")); got != "remote version" {
		t.Fatalf("backup mod.txt = %q, want the pre-sync content", got)
	}
	if _, err := gitOutput(remote, "cat-file", "-e", backup.Branch+":remote-scratch.txt"); err != nil {
		t.Fatalf("backup lost the remote-only file: %v", err)
	}
	// The reported discard list names what was replaced.
	if res.Applied.Discarded == nil || len(res.Applied.Discarded.Paths) == 0 {
		t.Fatalf("discarded paths were not reported: %+v", res.Applied.Discarded)
	}
	if beforeStatus == "" {
		t.Fatal("fixture should have been dirty on the remote")
	}
}

// TestBackupDiffEqualsPreSyncStatus proves the backup is a faithful "base + diff"
// record: its diff against its parent is exactly the remote's dirty state.
func TestBackupDiffEqualsPreSyncStatus(t *testing.T) {
	_, remote := pair(t)
	writeFile(t, remote, "mod.txt", "edited on the pod\n")
	writeFile(t, remote, "new-on-pod.txt", "new\n")
	preStatus := statusPorcelain(t, remote)

	backup, err := CreateBackup(remote, nil)
	if err != nil {
		t.Fatalf("CreateBackup: %v", err)
	}
	defer func() {
		_, _ = gitOutput(remote, "worktree", "remove", "--force", backup.Path)
		_, _ = gitOutput(remote, "branch", "-D", backup.Branch)
	}()

	diff := gitT(t, remote, "diff", "--name-only", backup.Branch+"^", backup.Branch)
	diffPaths := strings.Fields(diff)
	for _, want := range []string{"mod.txt", "new-on-pod.txt"} {
		found := false
		for _, got := range diffPaths {
			if got == want {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("backup diff %v does not mention %s (pre-sync status: %q)", diffPaths, want, preStatus)
		}
	}
	// The backup worktree is registered without a checkout: nothing is written
	// out until someone restores it — and then it is clean, because the content
	// is committed, not loose.
	entries, err := os.ReadDir(backup.Path)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() != ".git" {
			t.Fatalf("backup worktree should not be checked out: %s present", e.Name())
		}
	}
	cmd := exec.Command("git", "-C", backup.Path, "checkout", "-f")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("restoring the backup worktree: %v: %s", err, out)
	}
	if got := statusPorcelain(t, backup.Path); got != "" {
		t.Fatalf("backup worktree after checkout is not clean: %q", got)
	}
	// Its parent is the commit the checkout was on.
	if got, want := strings.TrimSpace(gitT(t, remote, "rev-parse", backup.Branch+"^")), backup.Head; got != want {
		t.Fatalf("backup parent = %s, want %s", got, want)
	}
}

// TestForceKeepsDiscardedCommitsReachable covers the "someone committed on the
// pod" case: the commits are gone from the branch but reachable from the backup.
func TestForceKeepsDiscardedCommitsReachable(t *testing.T) {
	local, remote := pair(t)
	remoteCommit := commit(t, remote, "committed on the pod")
	writeFile(t, local, "mod.txt", "local edit\n")

	up := &dirUploader{dir: remote}
	res, err := Sync(context.Background(), forceOpts(local, remote, up))
	if err != nil {
		t.Fatalf("forced sync: %v", err)
	}
	backup := res.Applied.Backup
	if backup == nil {
		t.Fatal("no backup")
	}
	if res.Applied.Discarded == nil || res.Applied.Discarded.Commits != 1 {
		t.Fatalf("discarded commits = %+v, want 1", res.Applied.Discarded)
	}
	if _, err := gitOutput(remote, "cat-file", "-e", remoteCommit+"^{commit}"); err != nil {
		t.Fatalf("discarded commit is no longer in the repository: %v", err)
	}
	// Commits alone need no working-tree snapshot: the branch at the old HEAD is
	// the whole backup (no worktree, no extra objects, nothing to clean up but
	// the branch).
	if backup.Path != "" || backup.Snapshot != "" {
		t.Fatalf("a commit-only discard took a snapshot: %+v", backup)
	}
	if backup.Commits != 1 {
		t.Fatalf("backup commits = %d, want 1", backup.Commits)
	}
	if got := strings.TrimSpace(gitT(t, remote, "rev-parse", backup.Branch)); got != remoteCommit {
		t.Fatalf("backup branch = %s, want the discarded commit %s", got, remoteCommit)
	}
	_, _ = gitOutput(remote, "branch", "-D", backup.Branch)
}

// TestForceAbortsWhenBackupFails makes sure a broken backup never leads to a
// destructive sync.
func TestForceAbortsWhenBackupFails(t *testing.T) {
	local, remote := pair(t)
	writeFile(t, local, "mod.txt", "local\n")
	writeFile(t, remote, "mod.txt", "remote\n")

	// A bogus git dir in the temp tree makes `worktree add` fail.
	t.Setenv("TMPDIR", filepath.Join(t.TempDir(), "does-not-exist"))
	beforeHead := strings.TrimSpace(gitT(t, remote, "rev-parse", "HEAD"))
	beforeStatus := statusPorcelain(t, remote)

	up := &dirUploader{dir: remote}
	_, err := Sync(context.Background(), forceOpts(local, remote, up))
	if err == nil {
		t.Fatal("expected the forced sync to abort when the backup cannot be created")
	}
	if got := strings.TrimSpace(gitT(t, remote, "rev-parse", "HEAD")); got != beforeHead {
		t.Fatalf("remote HEAD moved despite the failed backup: %s -> %s", beforeHead, got)
	}
	if got := statusPorcelain(t, remote); got != beforeStatus {
		t.Fatalf("remote content changed despite the failed backup: %q -> %q", beforeStatus, got)
	}
}

// TestNonForceCreatesNoBackup locks the promise that only force leaves traces.
func TestNonForceCreatesNoBackup(t *testing.T) {
	local, remote := pair(t)
	writeFile(t, local, "mod.txt", "changed\n")

	up := &dirUploader{dir: remote}
	res, err := Sync(context.Background(), syncOpts(local, remote, up))
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if res.Applied != nil && res.Applied.Backup != nil {
		t.Fatalf("non-forced sync created a backup: %+v", res.Applied.Backup)
	}
	if out := gitT(t, remote, "branch", "--list", "gitp2p-backup-*"); out != "" {
		t.Fatalf("non-forced sync left backup branches: %q", out)
	}
}

// TestForceDivergedHistories covers force across a diverged history.
func TestForceDivergedHistories(t *testing.T) {
	local, remote := pair(t)
	commit(t, local, "local only")
	writeFile(t, local, "mod.txt", "local\n")
	commit(t, remote, "remote only")

	up := &dirUploader{dir: remote}
	if _, err := Sync(context.Background(), syncOpts(local, remote, up)); err == nil {
		t.Fatal("expected a conflict without force")
	}
	res, err := Sync(context.Background(), forceOpts(local, remote, up))
	if err != nil {
		t.Fatalf("forced sync over a diverged history: %v", err)
	}
	if got, want := strings.TrimSpace(gitT(t, remote, "rev-parse", "HEAD")), strings.TrimSpace(gitT(t, local, "rev-parse", "HEAD")); got != want {
		t.Fatalf("remote HEAD = %s, want %s", got, want)
	}
	if res.State != StateDiverged {
		t.Fatalf("state = %s, want diverged", res.State)
	}
	if res.Applied == nil || res.Applied.Backup == nil {
		t.Fatal("no backup for the diverged force")
	}
	// Nothing was dirty there, so the backup is the branch and nothing else.
	if res.Applied.Backup.Path != "" || res.Applied.Backup.Snapshot != "" {
		t.Fatalf("a clean diverged force took a snapshot: %+v", res.Applied.Backup)
	}
	_, _ = gitOutput(remote, "branch", "-D", res.Applied.Backup.Branch)
}

// TestExcludesKeepTrackedFiles locks the rule that a pattern only drops
// *untracked* build output: a committed file inside artifacts/ is content and
// must travel with the snapshot (an earlier implementation deleted it remotely).
func TestExcludesKeepTrackedFiles(t *testing.T) {
	dir := initRepo(t)
	writeFile(t, dir, "artifacts/tracked.py", "print(1)\n")
	gitT(t, dir, "add", "-A")
	gitT(t, dir, "commit", "-q", "-m", "tracked artifact")

	// Untracked build output in the same directory must not appear at all.
	writeFile(t, dir, "artifacts/untracked.bin", "binary")
	snap, err := TakeSnapshot(dir, SnapshotOptions{})
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if snap.Dirty != 0 {
		t.Fatalf("dirty = %d, want 0 (untracked build output is excluded, the tracked file is unchanged)", snap.Dirty)
	}
	files := gitT(t, dir, "ls-tree", "-r", "--name-only", snap.Tree)
	if !strings.Contains(files, "artifacts/tracked.py") {
		t.Fatalf("snapshot lost the tracked file:\n%s", files)
	}
	if strings.Contains(files, "artifacts/untracked.bin") {
		t.Fatalf("snapshot kept the untracked build output:\n%s", files)
	}
	if snap.Tree != strings.TrimSpace(gitT(t, dir, "rev-parse", "HEAD^{tree}")) {
		t.Fatal("a clean checkout with build output must still equal HEAD's tree")
	}

	// Editing the tracked file is a real change and has to be reported.
	writeFile(t, dir, "artifacts/tracked.py", "print(2)\n")
	snap2, err := TakeSnapshot(dir, SnapshotOptions{})
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if snap2.Dirty != 1 || snap2.Paths[0].Path != "artifacts/tracked.py" {
		t.Fatalf("dirty = %d paths = %+v, want the tracked artifact", snap2.Dirty, snap2.Paths)
	}
}

// TestSyncCarriesTrackedFilesUnderExcludedDirs is the sync-level guard: the
// remote must end up with the committed file, not lose it.
func TestSyncCarriesTrackedFilesUnderExcludedDirs(t *testing.T) {
	local, remote := pair(t)
	writeFile(t, local, "artifacts/tracked.py", "print(1)\n")
	gitT(t, local, "add", "-A")
	gitT(t, local, "commit", "-q", "-m", "tracked artifact")
	writeFile(t, local, "artifacts/tracked.py", "print(2)\n") // modify it
	writeFile(t, local, "artifacts/untracked.bin", strings.Repeat("x", 4096))

	up := &dirUploader{dir: remote}
	if _, err := Sync(context.Background(), syncOpts(local, remote, up)); err != nil {
		t.Fatalf("sync: %v", err)
	}
	content, err := os.ReadFile(filepath.Join(remote, "artifacts/tracked.py"))
	if err != nil {
		t.Fatalf("tracked artifact missing on the remote: %v", err)
	}
	if string(content) != "print(2)\n" {
		t.Fatalf("tracked artifact = %q, want the modified content", content)
	}
	if _, err := os.Stat(filepath.Join(remote, "artifacts/untracked.bin")); err == nil {
		t.Fatal("untracked build output should not have been transferred")
	}
}
