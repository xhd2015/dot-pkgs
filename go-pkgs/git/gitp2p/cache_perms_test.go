package gitp2p

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// assertCacheGroupWritable fails for any entry a group member could not remove:
// removing needs write on the directory holding each entry, so every directory
// must be group-writable and files at least group-writable too.
func assertCacheGroupWritable(t *testing.T, root string) {
	t.Helper()
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return nil
		}
		perm := info.Mode().Perm()
		if d.IsDir() {
			if perm&0o070 != 0o070 {
				t.Errorf("%s: dir mode %o, want group rwx", p, perm)
			}
			if info.Mode()&os.ModeSetgid == 0 {
				t.Errorf("%s: dir has no setgid bit (mode %v)", p, info.Mode())
			}
			return nil
		}
		if perm&0o060 != 0o060 {
			t.Errorf("%s: file mode %o, want group rw", p, perm)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestCacheIsGroupUsableAfterInitAndFetch: a cache is created and grown by the
// server (root), so every directory it leaves behind must stay group-writable —
// otherwise a group member cannot delete the cache even though /work/repos is
// theirs.
func TestCacheIsGroupUsableAfterInitAndFetch(t *testing.T) {
	cache := filepath.Join(t.TempDir(), "cache")
	if err := initBareCache(cache, "git@example.com:x/y.git"); err != nil {
		t.Fatal(err)
	}
	assertCacheGroupWritable(t, cache)

	// A cache fetch adds object, pack and ref directories.
	work := initRepo(t)
	writeFile(t, work, "a.txt", "a\n")
	gitT(t, work, "add", "-A")
	gitT(t, work, "commit", "-q", "-m", "a")
	head := strings.TrimSpace(gitT(t, work, "rev-parse", "HEAD"))
	if err := FetchIntoCache(cache, writeBundleOf(t, work, head), nil); err != nil {
		t.Fatal(err)
	}
	assertCacheGroupWritable(t, cache)
}

// TestFixCachePermsRepairsWhatGitLeftBehind: something created before (or after)
// the hand-over — a plain 755 directory git made as root — is repaired, and a
// second run leaves an already-correct tree alone.
func TestFixCachePermsRepairsWhatGitLeftBehind(t *testing.T) {
	cache := filepath.Join(t.TempDir(), "cache")
	if err := initBareCache(cache, "git@example.com:x/y.git"); err != nil {
		t.Fatal(err)
	}
	// Simulate what git writes as the server's user: a fresh object directory.
	objects := filepath.Join(cache, "objects", "ab")
	if err := os.MkdirAll(objects, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(objects, "cd"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(objects, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(objects, "cd"), 0o644); err != nil {
		t.Fatal(err)
	}

	fixCachePerms(cache)
	assertCacheGroupWritable(t, cache)

	// Idempotent: nothing changes on a second pass.
	before, err := os.Stat(objects)
	if err != nil {
		t.Fatal(err)
	}
	fixCachePerms(cache)
	after, err := os.Stat(objects)
	if err != nil {
		t.Fatal(err)
	}
	if before.Mode() != after.Mode() {
		t.Fatalf("mode changed on a second pass: %v -> %v", before.Mode(), after.Mode())
	}
}
