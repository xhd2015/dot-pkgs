package gitp2p

import (
	"context"
	"os"
	"strings"
	"syscall"
	"testing"
)

// TestForceSkipsBackupWhenNothingIsDiscarded: a forced sync over a remote that
// has nothing to protect must not pay for a backup (a full-tree snapshot, incl.
// every ignored file).
func TestForceSkipsBackupWhenNothingIsDiscarded(t *testing.T) {
	local, remote := pair(t)
	writeFile(t, local, "mod.txt", "changed\n")

	up := &dirUploader{dir: remote}
	res, err := Sync(context.Background(), forceOpts(local, remote, up))
	if err != nil {
		t.Fatalf("forced sync: %v", err)
	}
	if got, want := readFile(t, remote, "mod.txt"), "changed\n"; got != want {
		t.Fatalf("remote content = %q, want %q", got, want)
	}
	if res.Applied == nil {
		t.Fatal("no applied report")
	}
	if res.Applied.Backup != nil {
		t.Fatalf("a backup was taken although nothing was discarded: %+v", res.Applied.Backup)
	}
}

// TestForceKeepsBackupWhenSomethingIsDiscarded is the other half: remote work
// is replaced, so the backup must still be there.
func TestForceKeepsBackupWhenSomethingIsDiscarded(t *testing.T) {
	local, remote := pair(t)
	writeFile(t, remote, "mod.txt", "edited on the pod\n")
	writeFile(t, local, "mod.txt", "local version\n")

	up := &dirUploader{dir: remote}
	res, err := Sync(context.Background(), forceOpts(local, remote, up))
	if err != nil {
		t.Fatalf("forced sync: %v", err)
	}
	if res.Applied == nil || res.Applied.Backup == nil {
		t.Fatalf("no backup for a force that replaced remote work: %+v", res.Applied)
	}
}

// TestApplyLeavesAFreshIndex: after an apply the checkout's index carries stat
// data git trusts, so the next snapshot (and `git status`) only stats files
// instead of re-hashing the whole tree.
func TestApplyLeavesAFreshIndex(t *testing.T) {
	local, remote := pair(t)
	writeFile(t, local, "mod.txt", "changed\n")
	writeFile(t, local, "added.txt", "new\n")

	up := &dirUploader{dir: remote}
	if _, err := Sync(context.Background(), syncOpts(local, remote, up)); err != nil {
		t.Fatalf("sync: %v", err)
	}
	// After the apply, a refresh must complain about the paths the sync wrote
	// and about nothing else: every other entry's stat data matches the working
	// tree, which is what keeps the next snapshot a stat-only pass.
	out, err := gitOutput(remote, "update-index", "--refresh")
	if err == nil {
		t.Fatalf("the applied paths are not reported as changed: %q", out)
	}
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if line == "" {
			continue
		}
		path := strings.TrimSuffix(line, ": needs update")
		if path != "mod.txt" && path != "added.txt" {
			t.Fatalf("a path the sync did not touch needs updating: %q (all: %q)", line, out)
		}
	}
	// And the snapshot still sees the applied content.
	snap, err := TakeSnapshot(remote, SnapshotOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if snap.Tree == "" || snap.Dirty == 0 {
		t.Fatalf("snapshot after apply = %+v", snap)
	}
}

// TestSnapshotAfterApplyMatchesWithoutRefresh: the refresh inside TakeSnapshot
// must not change what a snapshot reports.
func TestSnapshotAfterApplyMatchesWithoutRefresh(t *testing.T) {
	local, remote := pair(t)
	writeFile(t, local, "mod.txt", "changed\n")

	up := &dirUploader{dir: remote}
	if _, err := Sync(context.Background(), syncOpts(local, remote, up)); err != nil {
		t.Fatalf("sync: %v", err)
	}
	// The same snapshot computed with git's own view of the tree.
	want := strings.TrimSpace(gitT(t, remote, "rev-parse", "HEAD"))
	snap, err := TakeSnapshot(remote, SnapshotOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if snap.Head != want {
		t.Fatalf("head = %s, want %s", snap.Head, want)
	}
}

// TestChownPathsTouchesOnlyTheGivenPaths: chownPaths hands over the files an
// apply wrote (and their parent directories), not the whole tree.
func TestChownPathsTouchesOnlyTheGivenPaths(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(dir+"/a/b", 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"a/b/f1.txt", "a/b/f2.txt", "untouched.txt"} {
		if err := os.WriteFile(dir+"/"+f, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if os.Geteuid() != 0 {
		t.Skip("chown needs root to change ownership")
	}
	chownPaths(dir, "nobody", []Change{{Path: "a/b/f1.txt"}})
	// The file and its directory chain changed owner; the untouched one did not.
	assertOwned := func(rel string, want bool) {
		t.Helper()
		fi, err := os.Stat(dir + "/" + rel)
		if err != nil {
			t.Fatal(err)
		}
		// nobody's uid is 65534 on Linux; any non-root owner proves the chown ran.
		st, ok := fi.Sys().(*syscall.Stat_t)
		if !ok {
			t.Skip("no stat_t on this platform")
		}
		notRoot := st.Uid != 0
		if notRoot != want {
			t.Fatalf("%s: owned-by-other = %v, want %v", rel, notRoot, want)
		}
	}
	assertOwned("a/b/f1.txt", true)
	assertOwned("a/b/f2.txt", false)
	assertOwned("untouched.txt", false)
}
