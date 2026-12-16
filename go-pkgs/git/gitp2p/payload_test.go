package gitp2p

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestFilesOnlySyncDoesNotSeedTheScratchRepo: when the checkout already holds
// the remote head, the bundle is cut right there — nothing is copied into a
// scratch repository first. A large repository's history would otherwise travel
// for a handful of changed files.
func TestFilesOnlySyncDoesNotSeedTheScratchRepo(t *testing.T) {
	local, remote := pair(t)
	writeFile(t, local, "mod.txt", "changed\n")

	scratch := filepath.Join(t.TempDir(), "scratch")
	opts := syncOpts(local, remote, &dirUploader{dir: remote})
	opts.ScratchDir = scratch

	res, err := Sync(context.Background(), opts)
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if res.Action != "files" {
		t.Fatalf("action = %q, want files", res.Action)
	}
	// The scratch repository was created but nothing was fetched into it.
	count, err := gitOutput(scratch, "rev-list", "--all", "--count")
	if err != nil {
		t.Fatalf("inspect scratch: %v", err)
	}
	if got := strings.TrimSpace(count); got != "0" {
		t.Fatalf("scratch holds %s commit(s); a files-only sync must not seed it", got)
	}
	// The bundle went out anyway.
	if got, want := readFile(t, remote, "mod.txt"), "changed\n"; got != want {
		t.Fatalf("remote content = %q, want %q", got, want)
	}
}

// TestScratchDirIsReused: a persistent scratch directory survives between calls,
// so a repeated sync only transfers what is new.
func TestScratchDirIsReused(t *testing.T) {
	persist := filepath.Join(t.TempDir(), "scratch")
	dir, cleanup, err := scratchRepo("", persist)
	if err != nil {
		t.Fatalf("first scratchRepo: %v", err)
	}
	if dir != persist {
		t.Fatalf("scratch dir = %q, want %q", dir, persist)
	}
	// A commit made in the persistent repository has to survive the next call.
	marker := filepath.Join(dir, "MARKER")
	if err := os.WriteFile(marker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	cleanup()

	dir2, cleanup2, err := scratchRepo("", persist)
	if err != nil {
		t.Fatalf("second scratchRepo: %v", err)
	}
	defer cleanup2()
	if dir2 != persist {
		t.Fatalf("reused dir = %q, want %q", dir2, persist)
	}
	if _, err := os.Stat(filepath.Join(dir2, "MARKER")); err != nil {
		t.Fatalf("the persistent scratch was recreated instead of reused: %v", err)
	}
}

// TestSafeDirArgs: every git call on a checkout carries the ownership exception,
// so a git that enforces safe.directory (2.35+) still serves checkouts owned by
// the user while the bridge runs as root.
func TestSafeDirArgs(t *testing.T) {
	args := safeDirArgs("/tmp/some checkout")
	if len(args) != 2 || args[0] != "-c" {
		t.Fatalf("safeDirArgs = %v, want -c safe.directory=<dir>", args)
	}
	if !strings.HasPrefix(args[1], "safe.directory=") {
		t.Fatalf("safeDirArgs = %v", args)
	}
	if len(safeDirArgs("")) != 0 {
		t.Fatal("an empty dir needs no exception")
	}
}
