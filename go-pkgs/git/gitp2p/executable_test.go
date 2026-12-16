package gitp2p

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeExecutable puts a Mach-O header into path, enough for the executable
// detection (it reads the magic, not the program).
func writeExecutable(t *testing.T, dir, name string) {
	t.Helper()
	// 64-bit Mach-O little endian magic, then padding: any content after the
	// magic is irrelevant to the classifier.
	body := append([]byte{0xcf, 0xfa, 0xed, 0xfe}, []byte(strings.Repeat("x", 64))...)
	path := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, body, 0o755); err != nil {
		t.Fatal(err)
	}
}

// writePNG puts a PNG signature into path: an image is content, not a build
// artefact, and must keep syncing.
func writePNG(t *testing.T, dir, name string) {
	t.Helper()
	body := append([]byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}, []byte(strings.Repeat("x", 64))...)
	path := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, body, 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestSnapshotSkipsUntrackedExecutable: a binary built in the working tree is
// not part of the snapshot, so it is never sent.
func TestSnapshotSkipsUntrackedExecutable(t *testing.T) {
	dir := initRepo(t)
	writeFile(t, dir, "a.txt", "a\n")
	gitT(t, dir, "add", "-A")
	gitT(t, dir, "commit", "-q", "-m", "base")
	writeExecutable(t, dir, "built.bin")
	writeFile(t, dir, "edit.txt", "text\n")

	snap, err := TakeSnapshot(dir, SnapshotOptions{})
	if err != nil {
		t.Fatal(err)
	}
	files := gitT(t, dir, "ls-tree", "-r", "--name-only", snap.Tree)
	if strings.Contains(files, "built.bin") {
		t.Fatalf("the executable is in the snapshot:\n%s", files)
	}
	if !strings.Contains(files, "edit.txt") {
		t.Fatalf("the text file was dropped too:\n%s", files)
	}
	if len(snap.SkippedExecutables) != 1 || snap.SkippedExecutables[0] != "built.bin" {
		t.Fatalf("skipped executables = %v", snap.SkippedExecutables)
	}
}

// TestSnapshotSkipsForcedIgnoredExecutable: a forced snapshot stages what the
// checkout ignores, but an executable among those still stays out.
func TestSnapshotSkipsForcedIgnoredExecutable(t *testing.T) {
	dir := initRepo(t)
	writeIgnore(t, dir, "*.bin\n")
	writeFile(t, dir, "a.txt", "a\n")
	gitT(t, dir, "add", "-A")
	gitT(t, dir, "commit", "-q", "-m", "base")
	writeExecutable(t, dir, "debug.bin")

	snap, err := TakeSnapshot(dir, SnapshotOptions{IncludeIgnored: true})
	if err != nil {
		t.Fatal(err)
	}
	files := gitT(t, dir, "ls-tree", "-r", "--name-only", snap.Tree)
	if strings.Contains(files, "debug.bin") {
		t.Fatalf("a forced snapshot carries the executable:\n%s", files)
	}
}

// TestTrackedExecutableKeepsCommittedContent: a tracked binary that was rebuilt
// keeps the committed object in the snapshot — its bytes do not travel.
func TestTrackedExecutableKeepsCommittedContent(t *testing.T) {
	dir := initRepo(t)
	writeExecutable(t, dir, "tool.bin")
	writeFile(t, dir, "a.txt", "a\n")
	gitT(t, dir, "add", "-A")
	gitT(t, dir, "commit", "-q", "-m", "base")
	head := strings.TrimSpace(gitT(t, dir, "rev-parse", "HEAD"))

	// Rebuild it: same executable shape, different bytes.
	rebuilt := append([]byte{0xcf, 0xfa, 0xed, 0xfe}, []byte(strings.Repeat("y", 128))...)
	if err := os.WriteFile(filepath.Join(dir, "tool.bin"), rebuilt, 0o755); err != nil {
		t.Fatal(err)
	}

	snap, err := TakeSnapshot(dir, SnapshotOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(gitT(t, dir, "diff-tree", "-r", "--name-only", head, snap.Tree)); got != "" {
		t.Fatalf("the snapshot differs from HEAD:\n%s", got)
	}
	if snap.Dirty != 0 {
		t.Fatalf("a rebuilt executable counts as dirty: %d (%v)", snap.Dirty, snap.Paths)
	}
}

// TestDeletedExecutableIsStillSynced: deleting a tracked binary costs no bytes
// and has to be carried, or the two sides would differ forever.
func TestDeletedExecutableIsStillSynced(t *testing.T) {
	dir := initRepo(t)
	writeExecutable(t, dir, "tool.bin")
	gitT(t, dir, "add", "-A")
	gitT(t, dir, "commit", "-q", "-m", "base")
	gitT(t, dir, "rm", "-q", "tool.bin")

	snap, err := TakeSnapshot(dir, SnapshotOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(gitT(t, dir, "ls-tree", "-r", "--name-only", snap.Tree)); strings.Contains(got, "tool.bin") {
		t.Fatalf("the deletion was not carried:\n%s", got)
	}
	if snap.Dirty != 1 {
		t.Fatalf("the deletion is not reported dirty: %d", snap.Dirty)
	}
}

// TestImagesAndScriptsStillSync: only executables are skipped. An image and a
// shell script with the executable bit set keep syncing.
func TestImagesAndScriptsStillSync(t *testing.T) {
	dir := initRepo(t)
	writeFile(t, dir, "a.txt", "a\n")
	gitT(t, dir, "add", "-A")
	gitT(t, dir, "commit", "-q", "-m", "base")
	writePNG(t, dir, "shot.png")
	writeFile(t, dir, "run.sh", "#!/bin/sh\necho hi\n")
	if err := os.Chmod(filepath.Join(dir, "run.sh"), 0o755); err != nil {
		t.Fatal(err)
	}

	snap, err := TakeSnapshot(dir, SnapshotOptions{})
	if err != nil {
		t.Fatal(err)
	}
	files := gitT(t, dir, "ls-tree", "-r", "--name-only", snap.Tree)
	for _, want := range []string{"shot.png", "run.sh"} {
		if !strings.Contains(files, want) {
			t.Fatalf("%s was dropped:\n%s", want, files)
		}
	}
}

// TestForceDoesNotDeleteRemoteExecutable: a forced sync skips executables, so a
// binary that only the remote has must survive.
func TestForceDoesNotDeleteRemoteExecutable(t *testing.T) {
	local, remote := pair(t)
	writeExecutable(t, remote, "remote-tool.bin")
	writeFile(t, local, "mod.txt", "changed\n")

	up := &dirUploader{dir: remote}
	if _, err := Sync(context.Background(), forceOpts(local, remote, up)); err != nil {
		t.Fatalf("forced sync: %v", err)
	}
	if _, err := os.Stat(filepath.Join(remote, "remote-tool.bin")); err != nil {
		t.Fatalf("force deleted the remote executable: %v", err)
	}
	if got, want := readFile(t, remote, "mod.txt"), "changed\n"; got != want {
		t.Fatalf("remote content = %q, want %q", got, want)
	}
}

// TestExecutableDoesNotTravel: the end-to-end shape of the change — a large
// untracked executable is neither in the bundle nor on the remote.
func TestExecutableDoesNotTravel(t *testing.T) {
	local, remote := pair(t)
	writeExecutable(t, local, "big-build.bin")
	writeFile(t, local, "mod.txt", "text change\n")

	up := &dirUploader{dir: remote}
	res, err := Sync(context.Background(), forceOpts(local, remote, up))
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if res.Action == "noop" {
		t.Fatalf("the text change was not applied: %+v", res)
	}
	if _, err := os.Stat(filepath.Join(remote, "big-build.bin")); err == nil {
		t.Fatal("the executable was copied to the remote")
	}
	if res.Local.SkippedExecutables == nil {
		t.Fatal("the skipped executable is not reported")
	}
}
