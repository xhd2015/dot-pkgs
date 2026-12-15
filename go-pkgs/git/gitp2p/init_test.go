package gitp2p

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// dirInitializer is the in-process stand-in for the cache and init endpoints:
// it runs the very same LookupCache/FetchIntoCache/EnsureWorktree the server
// runs, on this machine's filesystem.
type dirInitializer struct {
	cacheRoot string
	lookups   int
	pushed    int
	pushBytes int64
	inits     int
	lastCache CacheInfo
}

func (d *dirInitializer) LookupCache(ctx context.Context, req CacheRequest) (CacheInfo, error) {
	d.lookups++
	info, err := LookupCache(d.cacheRoot, req)
	d.lastCache = info
	return info, err
}

func (d *dirInitializer) PushCache(ctx context.Context, cache string, bundle []byte, shallow []string) error {
	d.pushed++
	d.pushBytes += int64(len(bundle))
	f, err := os.CreateTemp("", "gitp2p-cache-*.bundle")
	if err != nil {
		return err
	}
	name := f.Name()
	defer os.Remove(name)
	if _, err := f.Write(bundle); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return FetchIntoCache(cache, name, shallow)
}

func (d *dirInitializer) InitWorktree(ctx context.Context, req InitRequest) (InitResult, error) {
	d.inits++
	return EnsureWorktree(req.Cache, req)
}

// initFixture returns a local repo with an origin, a cache root and an empty
// destination, which is the shape of a first sync.
func initFixture(t *testing.T) (local, cacheRoot, target string, init *dirInitializer) {
	t.Helper()
	local = initRepo(t)
	writeFile(t, local, "keep.txt", "keep\n")
	writeFile(t, local, "mod.txt", "one\n")
	gitT(t, local, "add", "-A")
	gitT(t, local, "commit", "-q", "-m", "files")
	gitT(t, local, "remote", "add", "origin", "git@github.com:xhd2015/demo.git")

	cacheRoot = filepath.Join(t.TempDir(), "repos")
	if err := os.MkdirAll(cacheRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	target = filepath.Join(t.TempDir(), "workspaces", "demo")
	init = &dirInitializer{cacheRoot: cacheRoot}
	return local, cacheRoot, target, init
}

func initOpts(local, target string, init *dirInitializer) SyncOptions {
	opts := SyncOptions{
		Local:       local,
		Remote:      target,
		Facts:       fakeFacts{dir: target},
		Fetcher:     localFetcher{dir: target},
		Uploader:    &dirUploader{dir: target},
		Initializer: init,
		Force:       true,
	}
	return opts
}

// TestInitCreatesWorktreeFromCache: a forced sync into a missing path clones into
// a cache and adds a worktree there, then copies the dirty files.
func TestInitCreatesWorktreeFromCache(t *testing.T) {
	local, cacheRoot, target, init := initFixture(t)
	writeFile(t, local, "mod.txt", "dirty edit\n")
	writeFile(t, local, "new-file.txt", "new\n")

	res, err := Sync(context.Background(), initOpts(local, target, init))
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if res.Init == nil {
		t.Fatal("no init report")
	}
	if res.Init.RemoteState != StatePathMissing {
		t.Fatalf("remote state = %q", res.Init.RemoteState)
	}
	if !res.Init.Cache.Created {
		t.Fatalf("cache was not created: %+v", res.Init.Cache)
	}
	if want := filepath.Join(cacheRoot, "demo"); res.Init.Cache.Cache != want {
		t.Fatalf("cache = %q, want %q", res.Init.Cache.Cache, want)
	}
	if !res.Init.Worktree.Created || res.Init.Worktree.Branch != "master" {
		t.Fatalf("worktree = %+v", res.Init.Worktree)
	}
	if res.Init.CloneBytes == 0 {
		t.Fatal("clone bytes = 0, expected the history to travel")
	}
	// The target is a worktree of the cache, not an independent clone.
	if got := gitT(t, target, "rev-parse", "--git-common-dir"); !strings.Contains(got, "demo.git") && !strings.Contains(got, filepath.Join(cacheRoot, "demo")) {
		t.Fatalf("common dir = %q, expected the cache", got)
	}
	// The dirty state travelled too: init is "clone + dirty copy".
	if got := strings.TrimSpace(gitT(t, target, "show", "HEAD:mod.txt")); got != "one" {
		t.Fatalf("HEAD:mod.txt = %q", got)
	}
	if got := readFile(t, target, "mod.txt"); got != "dirty edit\n" {
		t.Fatalf("mod.txt on the remote = %q, want the local edit", got)
	}
	if got := readFile(t, target, "new-file.txt"); got != "new\n" {
		t.Fatalf("new-file.txt = %q", got)
	}
}

// TestInitIntoEmptyDirectory: an existing but empty directory is initialised the
// same way.
func TestInitIntoEmptyDirectory(t *testing.T) {
	local, _, target, init := initFixture(t)
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	res, err := Sync(context.Background(), initOpts(local, target, init))
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if res.Init == nil || res.Init.RemoteState != StatePathEmpty {
		t.Fatalf("init report = %+v", res.Init)
	}
	if !isCheckout(target) {
		t.Fatal("target is not a checkout after init")
	}
}

// TestInitRequiresForce: creating a checkout is a destructive act, so a plain
// sync refuses and changes nothing.
func TestInitRequiresForce(t *testing.T) {
	local, cacheRoot, target, init := initFixture(t)
	opts := initOpts(local, target, init)
	opts.Force = false

	_, err := Sync(context.Background(), opts)
	if err == nil {
		t.Fatal("expected a refusal")
	}
	ce, ok := err.(*ConflictError)
	if !ok {
		t.Fatalf("error = %T %v", err, err)
	}
	if !strings.Contains(ce.Reason, StatePathMissing) {
		t.Fatalf("reason = %q", ce.Reason)
	}
	if _, statErr := os.Stat(target); !os.IsNotExist(statErr) {
		t.Fatal("the target was created without --force-match-local")
	}
	if dirs := cacheDirs(t, cacheRoot); len(dirs) != 0 {
		t.Fatalf("the cache root was touched: %v", dirs)
	}
	if init.lookups != 0 || init.inits != 0 {
		t.Fatal("the initialiser must not be called without --force-match-local")
	}
}

// TestInitRefusesNonEmptyNonRepo: never initialise over content that is not a
// checkout.
func TestInitRefusesNonEmptyNonRepo(t *testing.T) {
	local, _, target, init := initFixture(t)
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, target, "notes.txt", "keep me\n")

	_, err := Sync(context.Background(), initOpts(local, target, init))
	if err == nil {
		t.Fatal("expected a refusal")
	}
	if !strings.Contains(err.Error(), "not a git checkout") {
		t.Fatalf("error = %v", err)
	}
	if got := readFile(t, target, "notes.txt"); got != "keep me\n" {
		t.Fatalf("existing content was modified: %q", got)
	}
}

// TestInitReusesCacheByOrigin: the second project with the same origin shares
// one cache and imports nothing.
func TestInitReusesCacheByOrigin(t *testing.T) {
	local, cacheRoot, target, init := initFixture(t)
	first, err := Sync(context.Background(), initOpts(local, target, init))
	if err != nil {
		t.Fatalf("first sync: %v", err)
	}
	if !first.Init.Cache.Created {
		t.Fatal("first sync did not create the cache")
	}

	// A second destination for the same origin: the cache is reused and the
	// commit is already there, so no bundle travels.
	other := filepath.Join(t.TempDir(), "workspaces", "demo-wt")
	second, err := Sync(context.Background(), initOpts(local, other, init))
	if err != nil {
		t.Fatalf("second sync: %v", err)
	}
	if second.Init.Cache.Created {
		t.Fatalf("cache was created twice: %+v", second.Init.Cache)
	}
	if !second.Init.Cache.Reused || !second.Init.Cache.HasCommit {
		t.Fatalf("cache = %+v, want reused with the commit present", second.Init.Cache)
	}
	if second.Init.CloneBytes != 0 {
		t.Fatalf("clone bytes = %d, want 0 when the cache already has the commit", second.Init.CloneBytes)
	}
	if got := init.pushed; got != 1 {
		t.Fatalf("pushed %d bundles, want 1 (the second sync must reuse the objects)", got)
	}
	if dirs := cacheDirs(t, cacheRoot); len(dirs) != 1 {
		t.Fatalf("cache root has %d repositories, want the single cache: %v", len(dirs), dirs)
	}
	if !isCheckout(other) {
		t.Fatal("the second target is not a checkout")
	}
}

// TestInitCacheNameCollision: a different origin with the same directory name
// gets a suffix instead of sharing the cache.
func TestInitCacheNameCollision(t *testing.T) {
	local, cacheRoot, target, init := initFixture(t)
	if _, err := Sync(context.Background(), initOpts(local, target, init)); err != nil {
		t.Fatalf("first sync: %v", err)
	}

	// A different repository that happens to share the basename "demo".
	otherLocal := initRepo(t)
	writeFile(t, otherLocal, "x.txt", "x\n")
	gitT(t, otherLocal, "add", "-A")
	gitT(t, otherLocal, "commit", "-q", "-m", "other")
	// Same repository name, different owner: the directory collides but the
	// origin does not match, so it must not share the cache.
	gitT(t, otherLocal, "remote", "add", "origin", "git@github.com:someone-else/demo.git")

	target2 := filepath.Join(t.TempDir(), "workspaces", "demo2")
	res, err := Sync(context.Background(), initOpts(otherLocal, target2, init))
	if err != nil {
		t.Fatalf("second repo sync: %v", err)
	}
	if want := filepath.Join(cacheRoot, "demo-1"); res.Init.Cache.Cache != want {
		t.Fatalf("cache = %q, want %q", res.Init.Cache.Cache, want)
	}
	if _, err := os.Stat(filepath.Join(cacheRoot, "demo")); err != nil {
		t.Fatalf("the first cache was disturbed: %v", err)
	}
}

// TestNormalizeOrigin: the ssh and https spellings of one repository have to
// match, or the cache is missed and the history is cloned twice.
func TestNormalizeOrigin(t *testing.T) {
	cases := map[string]string{
		"git@github.com:xhd2015/ai-critic.git":                     "github.com/xhd2015/ai-critic",
		"ssh://git@github.com/xhd2015/dot-pkgs":                    "github.com/xhd2015/dot-pkgs",
		"ssh://git@github.com/xhd2015/my-private-working-note.git": "github.com/xhd2015/my-private-working-note",
		"https://github.com/xhd2015/ai-critic.git":                 "github.com/xhd2015/ai-critic",
		"https://github.com/xhd2015/ai-critic":                     "github.com/xhd2015/ai-critic",
		"git@github.com:xhd2015/ai-critic":                         "github.com/xhd2015/ai-critic",
	}
	for in, want := range cases {
		got, err := NormalizeOrigin(in)
		if err != nil {
			t.Fatalf("NormalizeOrigin(%q): %v", in, err)
		}
		if got != want {
			t.Fatalf("NormalizeOrigin(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestLookupCacheFindsExistingCheckout: a repository cloned by other means under
// the cache root is reused rather than cloned again.
func TestLookupCacheFindsExistingCheckout(t *testing.T) {
	local, cacheRoot, target, init := initFixture(t)
	// Pretend someone had already cloned this origin into the cache root under a
	// different directory name.
	existing := filepath.Join(cacheRoot, "handmade")
	gitT(t, local, "clone", "-q", "--bare", local, existing)
	gitT(t, existing, "remote", "set-url", "origin", "ssh://git@github.com/xhd2015/demo")

	res, err := Sync(context.Background(), initOpts(local, target, init))
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if res.Init.Cache.Cache != existing {
		t.Fatalf("cache = %q, want the existing %q", res.Init.Cache.Cache, existing)
	}
	if res.Init.Cache.Created {
		t.Fatal("an existing cache was re-created")
	}
	if res.Init.CloneBytes != 0 {
		t.Fatalf("clone bytes = %d, want 0 for a cache that already has the commit", res.Init.CloneBytes)
	}
}

// TestInitIsIdempotent: after the first sync the path is a checkout, so the next
// sync takes the ordinary incremental route.
func TestInitIsIdempotent(t *testing.T) {
	local, _, target, init := initFixture(t)
	if _, err := Sync(context.Background(), initOpts(local, target, init)); err != nil {
		t.Fatalf("first sync: %v", err)
	}
	inits := init.inits

	opts := initOpts(local, target, init)
	opts.Force = false
	res, err := Sync(context.Background(), opts)
	if err != nil {
		t.Fatalf("second sync: %v", err)
	}
	if res.Init != nil {
		t.Fatalf("second sync initialised again: %+v", res.Init)
	}
	if init.inits != inits {
		t.Fatalf("init ran %d extra times", init.inits-inits)
	}
	if !res.Noop {
		t.Fatalf("action = %q, want noop", res.Action)
	}
}

// TestEnsureWorktreeDetachedWhenBranchBusy: a branch already checked out in the
// cache is not stolen; the worktree is created detached with a warning.
func TestEnsureWorktreeDetachedWhenBranchBusy(t *testing.T) {
	local, cacheRoot, target, init := initFixture(t)
	first, err := Sync(context.Background(), initOpts(local, target, init))
	if err != nil {
		t.Fatalf("first sync: %v", err)
	}
	cache := first.Init.Cache.Cache
	// A plain clone (not bare) has its own working tree with master checked out.
	plain := filepath.Join(cacheRoot, "plain")
	gitT(t, local, "clone", "-q", local, plain)
	gitT(t, plain, "remote", "set-url", "origin", "https://github.com/xhd2015/demo.git")

	head := strings.TrimSpace(gitT(t, local, "rev-parse", "HEAD"))
	res, err := EnsureWorktree(plain, InitRequest{
		Cache: plain, Commit: head, Branch: "master", Target: target + "-2",
	})
	if err != nil {
		t.Fatalf("EnsureWorktree: %v", err)
	}
	if !res.Detached {
		t.Fatalf("expected a detached worktree, got %+v", res)
	}
	if res.Warning == "" {
		t.Fatal("a detached fallback must warn")
	}
	if !isCheckout(target + "-2") {
		t.Fatal("no worktree was created")
	}
	// The original checkout still owns its branch.
	if got := strings.TrimSpace(gitT(t, plain, "rev-parse", "--abbrev-ref", "HEAD")); got != "master" {
		t.Fatalf("the cache's own checkout moved to %q", got)
	}
	_ = cache
}

// TestEnsureWorktreeRejectsEmptyRequest keeps the endpoint honest.
func TestEnsureWorktreeRejectsEmptyRequest(t *testing.T) {
	if _, err := EnsureWorktree("", InitRequest{}); err == nil {
		t.Fatal("expected an error")
	}
}

// cacheDirs lists the repositories under a cache root (the index file is not
// one of them).
func cacheDirs(t *testing.T, cacheRoot string) []string {
	t.Helper()
	entries, err := os.ReadDir(cacheRoot)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			out = append(out, e.Name())
		}
	}
	return out
}

func readFile(t *testing.T, dir, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	return string(b)
}

var _ = fmt.Sprintf
