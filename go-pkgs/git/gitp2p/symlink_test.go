package gitp2p

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// treeModeOf answers a path's mode in a tree ("120000" for a symlink).
func treeModeOf(t *testing.T, dir, tree, path string) string {
	t.Helper()
	out := gitT(t, dir, "ls-tree", "-r", tree)
	for _, line := range strings.Split(out, "\n") {
		meta, rest, ok := strings.Cut(line, "\t")
		if ok && rest == path {
			return strings.Fields(meta)[0]
		}
	}
	return ""
}

// treeBlobOf answers the blob id of a path in a tree.
func treeBlobOf(t *testing.T, dir, tree, path string) string {
	t.Helper()
	out := gitT(t, dir, "ls-tree", "-r", tree)
	for _, line := range strings.Split(out, "\n") {
		meta, rest, ok := strings.Cut(line, "\t")
		if ok && rest == path {
			return strings.Fields(meta)[2]
		}
	}
	return ""
}

// TestSymlinkIsRelativized: a symlink travels as a symlink, and an absolute
// target becomes relative so it still resolves on the other machine.
func TestSymlinkIsRelativized(t *testing.T) {
	repo := initRepo(t)
	writeFile(t, repo, "a/b/target.txt", "x\n")
	linkDir := filepath.Join(repo, "a", "b")
	if err := os.MkdirAll(linkDir, 0o755); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(linkDir, "target.txt")
	if err := os.Symlink(target, filepath.Join(linkDir, "abs-link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("target.txt", filepath.Join(linkDir, "rel-link")); err != nil {
		t.Fatal(err)
	}

	snap, err := TakeSnapshot(repo, SnapshotOptions{Excludes: []string{}})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a/b/abs-link", "a/b/rel-link"} {
		if mode := treeModeOf(t, repo, snap.Tree, name); mode != "120000" {
			t.Fatalf("%s is mode %q in the tree, want a symlink", name, mode)
		}
	}
	blob := treeBlobOf(t, repo, snap.Tree, "a/b/abs-link")
	content := gitT(t, repo, "cat-file", "-p", blob)
	if content != "target.txt" {
		t.Fatalf("absolute target was not relativized: %q", content)
	}
	// The relativized link still resolves to the same file from its directory.
	resolved := filepath.Join(linkDir, content)
	if resolved != target {
		t.Fatalf("relativized target %q does not resolve to %q", resolved, target)
	}
	// A relative target is left exactly as it was.
	if rel := gitT(t, repo, "cat-file", "-p", treeBlobOf(t, repo, snap.Tree, "a/b/rel-link")); rel != "target.txt" {
		t.Fatalf("relative target changed: %q", rel)
	}
}

// TestSymlinkOutsideRepoIsRelativizedToo: it is a cheap entry to mirror, no
// matter where it points.
func TestSymlinkOutsideRepoIsRelativizedToo(t *testing.T) {
	repo := initRepo(t)
	writeFile(t, repo, "sub/dir/file.txt", "x\n")
	if err := os.Symlink("/opt/elsewhere/bin", filepath.Join(repo, "sub", "outside")); err != nil {
		t.Fatal(err)
	}
	snap, err := TakeSnapshot(repo, SnapshotOptions{Excludes: []string{}})
	if err != nil {
		t.Fatal(err)
	}
	blob := treeBlobOf(t, repo, snap.Tree, "sub/outside")
	content := gitT(t, repo, "cat-file", "-p", blob)
	if filepath.IsAbs(content) {
		t.Fatalf("an absolute target survives: %q", content)
	}
	resolved, err := filepath.Abs(filepath.Join(repo, "sub", content))
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Clean(resolved) != "/opt/elsewhere/bin" {
		t.Fatalf("relative target %q resolves to %s, want /opt/elsewhere/bin", content, resolved)
	}
}

// TestSymlinkToABinaryIsNotDropped: the executable filter must not follow the
// link — a link is a cheap entry, not a build output.
func TestSymlinkToABinaryIsNotDropped(t *testing.T) {
	repo := initRepo(t)
	// An ELF header is enough for the detector to call the target executable.
	binaryPath := filepath.Join(repo, "tool-elf")
	if err := os.WriteFile(binaryPath, append([]byte{0x7f, 'E', 'L', 'F'}, make([]byte, 128)...), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("tool-elf", filepath.Join(repo, "link-to-tool")); err != nil {
		t.Fatal(err)
	}

	snap, err := TakeSnapshot(repo, SnapshotOptions{Excludes: []string{}})
	if err != nil {
		t.Fatal(err)
	}
	for _, skipped := range snap.SkippedExecutables {
		if skipped == "link-to-tool" {
			t.Fatal("a symlink pointing at a binary was dropped as an executable")
		}
	}
	if mode := treeModeOf(t, repo, snap.Tree, "link-to-tool"); mode != "120000" {
		t.Fatalf("the symlink is mode %q in the tree", mode)
	}
	// The binary itself is still kept out: each machine builds its own.
	if mode := treeModeOf(t, repo, snap.Tree, "tool-elf"); mode != "" {
		t.Fatalf("the executable binary stayed in the tree as %q", mode)
	}
}

// TestSyncCarriesTheSymlink: both sides end up with the same link, pointing at
// the same relative place.
func TestSyncCarriesTheSymlink(t *testing.T) {
	local, remote := pair(t)
	if err := os.MkdirAll(filepath.Join(local, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	abs := filepath.Join(local, "docs", "doc.md")
	if err := os.WriteFile(abs, []byte("doc\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(abs, filepath.Join(local, "docs", "latest.md")); err != nil {
		t.Fatal(err)
	}

	up := &dirUploader{dir: remote}
	if _, err := Sync(t.Context(), syncOpts(local, remote, up)); err != nil {
		t.Fatal(err)
	}
	target, err := os.Readlink(filepath.Join(remote, "docs", "latest.md"))
	if err != nil {
		t.Fatalf("the remote has no symlink: %v", err)
	}
	if target != "doc.md" {
		t.Fatalf("remote link target = %q, want the relative doc.md", target)
	}
}

// TestConflictKinds: what a blocked path is decides the wording — an untracked
// pod-only file is not the same problem as somebody's edit.
func TestConflictKinds(t *testing.T) {
	conflicts := classifyPaths(
		Snapshot{Paths: []Change{{Path: "both.txt", Blob: "aaa"}}},
		Facts{Changes: []Change{
			{Path: "both.txt", Blob: "bbb", Status: "M"},
			{Path: "new.txt", Blob: "ccc", Status: "A"},
			{Path: "edited.txt", Blob: "ddd", Status: "M"},
			{Path: "gone.txt", Status: "D"},
		}},
	)
	want := map[string]string{
		"both.txt": "both-edited", "new.txt": "untracked",
		"edited.txt": "modified", "gone.txt": "deleted",
	}
	if len(conflicts) != len(want) {
		t.Fatalf("conflicts = %+v", conflicts)
	}
	for _, c := range conflicts {
		if c.Kind != want[c.Path] {
			t.Errorf("%s: kind = %q, want %q", c.Path, c.Kind, want[c.Path])
		}
	}
	detail := strings.Join(conflictDetail(conflicts), " ")
	if !strings.Contains(detail, "new.txt (untracked)") || !strings.Contains(detail, "edited.txt (modified)") {
		t.Fatalf("detail = %s", detail)
	}
}

// TestMissingPathConflictKind: a missing path is the first sync, and says so
// instead of talking about replacing edits.
func TestMissingPathConflictKind(t *testing.T) {
	local, remote := pair(t)
	// The target does not exist yet.
	missing := filepath.Join(remote, "not-there")
	up := &dirUploader{dir: missing}
	_, err := Sync(t.Context(), SyncOptions{
		Local: local, Remote: missing, Facts: fakeFacts{dir: missing},
		Fetcher: localFetcher{dir: missing}, Uploader: up,
	})
	conflict, ok := err.(*ConflictError)
	if !ok {
		t.Fatalf("err = %v (%T), want a conflict", err, err)
	}
	if conflict.Kind != "remote-missing" {
		t.Fatalf("kind = %q", conflict.Kind)
	}
	if strings.Contains(strings.Join(conflict.Detail, " "), "--force-match-local") {
		t.Fatalf("a first sync must not read like replacing edits: %v", conflict.Detail)
	}
}
