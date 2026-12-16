package gitp2p

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// TestRecordCacheUpserts: a cache registered twice is one entry that remembers
// when it was last used, not two entries that disagree.
func TestRecordCacheUpserts(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "repo-a")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}

	recordCache(root, loadIndex(root), "github.com/x/y", "git@github.com:x/y.git", dir, true, CacheRequest{User: "alice", Branch: "main"})
	recordCache(root, loadIndex(root), "github.com/x/y", "git@github.com:x/y.git", dir, false, CacheRequest{User: "bob"})

	repos, err := LoadRepos(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(repos) != 1 {
		t.Fatalf("entries = %d, want 1: %+v", len(repos), repos)
	}
	repo := repos[0]
	if repo.Name != "repo-a" || repo.Path != dir {
		t.Fatalf("repo = %+v", repo)
	}
	if repo.CreatedBy != "alice" {
		t.Fatalf("created_by = %q, want the first writer", repo.CreatedBy)
	}
	if repo.LastUser != "bob" {
		t.Fatalf("last_user = %q", repo.LastUser)
	}
	if repo.CreatedAt == "" || repo.LastUsedAt == "" {
		t.Fatalf("times are missing: %+v", repo)
	}
	if repo.Baseline != "main" {
		t.Fatalf("baseline = %q", repo.Baseline)
	}
}

// TestRegistryV1StillReads: a pod upgraded in place keeps its old registry.
func TestRegistryV1StillReads(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "old-repo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	v1 := `{"version":1,"entries":[{"origin":"https://github.com/x/old","normalized":"github.com/x/old","path":"` + dir + `","created_at":"2026-12-15T12:00:00+08:00"}]}`
	if err := os.WriteFile(indexFile(root), []byte(v1), 0o644); err != nil {
		t.Fatal(err)
	}
	repos, err := LoadRepos(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(repos) != 1 || repos[0].Name != "old-repo" {
		t.Fatalf("repos = %+v", repos)
	}
	// Writing back upgrades the version without losing the entry.
	recordCache(root, loadIndex(root), "github.com/x/old", "https://github.com/x/old", dir, false, CacheRequest{User: "alice"})
	var written cacheIndex
	data, err := os.ReadFile(indexFile(root))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &written); err != nil {
		t.Fatal(err)
	}
	if written.Version != indexVersion {
		t.Fatalf("version = %d, want %d", written.Version, indexVersion)
	}
	if len(written.Entries) != 1 || written.Entries[0].CreatedAt != "2026-12-15T12:00:00+08:00" {
		t.Fatalf("entry lost its history: %+v", written.Entries)
	}
}

// TestRegistryConcurrentWrites: several users sync at once; every repository
// they create has to survive.
func TestRegistryConcurrentWrites(t *testing.T) {
	root := t.TempDir()
	const writers = 8
	var wg sync.WaitGroup
	for i := 0; i < writers; i++ {
		dir := filepath.Join(root, "repo-"+string(rune('a'+i)))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		wg.Add(1)
		go func(dir string) {
			defer wg.Done()
			recordCache(root, loadIndex(root), "github.com/x/"+filepath.Base(dir), "git@github.com:x/"+filepath.Base(dir)+".git", dir, true, CacheRequest{User: "u"})
		}(dir)
	}
	wg.Wait()

	var idx cacheIndex
	data, err := os.ReadFile(indexFile(root))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &idx); err != nil {
		t.Fatalf("the registry is not valid JSON after concurrent writes: %v", err)
	}
	if len(idx.Entries) != writers {
		t.Fatalf("entries = %d, want %d", len(idx.Entries), writers)
	}
}

// TestLoadReposMarksStale: an entry whose directory is gone is reported, not
// hidden — a listing that looked complete would be the wrong answer.
func TestLoadReposMarksStale(t *testing.T) {
	root := t.TempDir()
	present := filepath.Join(root, "here")
	if err := os.MkdirAll(present, 0o755); err != nil {
		t.Fatal(err)
	}
	recordCache(root, loadIndex(root), "github.com/x/here", "git@github.com:x/here.git", present, true, CacheRequest{})
	recordCache(root, loadIndex(root), "github.com/x/gone", "git@github.com:x/gone.git", filepath.Join(root, "gone"), true, CacheRequest{})

	repos, err := LoadRepos(root)
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]Repo{}
	for _, repo := range repos {
		byName[repo.Name] = repo
	}
	if byName["here"].Stale {
		t.Fatal("an existing cache was marked stale")
	}
	if !byName["gone"].Stale {
		t.Fatalf("a missing cache was not marked stale: %+v", byName["gone"])
	}
}

// TestParseWorktreeList covers the porcelain blocks git emits: the cache itself,
// a branch worktree, a detached one, plus locked and prunable markers.
func TestParseWorktreeList(t *testing.T) {
	data := "worktree /work/repos/ai\n" +
		"HEAD b7f1c2ad00000000000000000000000000000000\n" +
		"bare\n" +
		"\n" +
		"worktree /work/users/modern-go/Projects/ai\n" +
		"HEAD 3ac9d10000000000000000000000000000000000\n" +
		"branch refs/heads/feat/x\n" +
		"locked maintenance\n" +
		"\n" +
		"worktree /work/users/codelens-dev/Projects/ai\n" +
		"HEAD 9d2b1170000000000000000000000000000000000\n" +
		"detached\n" +
		"prunable gitdir file points to non-existent location\n"
	worktrees := parseWorktreeList(data)
	if len(worktrees) != 3 {
		t.Fatalf("worktrees = %+v", worktrees)
	}
	if !worktrees[0].Bare || worktrees[0].Path != "/work/repos/ai" {
		t.Fatalf("first = %+v, want the bare cache", worktrees[0])
	}
	if worktrees[1].Branch != "feat/x" || !worktrees[1].Locked {
		t.Fatalf("second = %+v", worktrees[1])
	}
	if !worktrees[2].Detached || !worktrees[2].Prunable {
		t.Fatalf("third = %+v", worktrees[2])
	}
}

// TestListWorktreesFromGit: the cache is marked as such and the worktree added
// from it shows up with its branch — the whole point of "live, not registry".
func TestListWorktreesFromGit(t *testing.T) {
	root := t.TempDir()
	cache := filepath.Join(root, "cache")
	gitT(t, root, "init", "-q", cache)
	gitT(t, cache, "config", "user.email", "t@example.com")
	gitT(t, cache, "config", "user.name", "t")
	writeFile(t, cache, "a.txt", "a\n")
	gitT(t, cache, "add", "-A")
	gitT(t, cache, "commit", "-q", "-m", "base")

	worktree := filepath.Join(root, "wt")
	gitT(t, cache, "worktree", "add", "-q", "-b", "feature", worktree)

	worktrees, err := ListWorktrees(Repo{Name: "cache", Path: cache})
	if err != nil {
		t.Fatal(err)
	}
	if len(worktrees) != 2 {
		t.Fatalf("worktrees = %+v", worktrees)
	}
	if !worktrees[0].Cache {
		t.Fatalf("the cache itself is not marked: %+v", worktrees[0])
	}
	found := false
	for _, wt := range worktrees {
		if samePath(wt.Path, worktree) && wt.Branch == "feature" && wt.Head != "" {
			found = true
		}
	}
	if !found {
		t.Fatalf("the added worktree is missing: %+v", worktrees)
	}
}

// TestListWorktreesReportsABrokenCache: one unreadable directory keeps its error
// and does not stop the others.
func TestListWorktreesReportsABrokenCache(t *testing.T) {
	root := t.TempDir()
	broken := filepath.Join(root, "broken")
	if err := os.MkdirAll(broken, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := ListWorktrees(Repo{Name: "broken", Path: broken}); err == nil {
		t.Fatal("a directory that is not a repository must fail")
	}
}

// TestTreeRendering: the connectors are the familiar tree(1) output.
func TestTreeRendering(t *testing.T) {
	lines := Tree("/work/repos", "2 repo(s)", []string{"a", "b"})
	if len(lines) != 3 {
		t.Fatalf("lines = %v", lines)
	}
	if !strings.HasPrefix(lines[0], "/work/repos  2 repo(s)") {
		t.Fatalf("root = %q", lines[0])
	}
	if !strings.HasPrefix(lines[1], "├── ") || !strings.HasPrefix(lines[2], "└── ") {
		t.Fatalf("connectors = %v", lines)
	}
	// A repository with no origin still renders a usable line.
	line := RepoLine(Repo{Name: "scratch", Path: "/work/repos/scratch", CreatedAt: "2026-12-16T09:10:00+08:00", Stale: true})
	if !strings.Contains(line, "(no origin)") || !strings.Contains(line, "stale") {
		t.Fatalf("line = %q", line)
	}
	wt := WorktreeLine(Worktree{Path: "/work/repos/ai", Head: "b7f1c2ad0000", Bare: true, Cache: true})
	if !strings.Contains(wt, "cache") || !strings.Contains(wt, "(bare)") {
		t.Fatalf("worktree line = %q", wt)
	}
}
