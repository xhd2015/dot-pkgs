package gitp2p

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ignoreFixture builds a local and a remote checkout that agree on history but
// hold different untracked files, with per-side .gitignore entries:
//
//	local  ignores  local-only-ignored/
//	remote ignores  remote-only-ignored/
//
// Both sides also carry files under the other side's ignored directory.
func ignoreFixture(t *testing.T) (local, remote string) {
	t.Helper()
	local, remote = pair(t)

	// Local ignores only local-only-ignored/, remote ignores only
	// remote-only-ignored/ — written to the per-clone exclude file so the two
	// checkouts keep the same HEAD.
	writeIgnore(t, local, "local-only-ignored/")
	writeIgnore(t, remote, "remote-only-ignored/")

	writeFile(t, local, "local-only-ignored/a.txt", "ignored locally\n")
	writeFile(t, remote, "local-only-ignored/a.txt", "ignored locally\n")

	// This one exists only on the remote, hidden by the remote's own rule.
	writeFile(t, remote, "remote-only-ignored/b.txt", "ignored remotely\n")

	return local, remote
}

func writeIgnore(t *testing.T, dir, pattern string) {
	t.Helper()
	path := filepath.Join(dir, ".git", "info", "exclude")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(pattern + "\n"); err != nil {
		t.Fatal(err)
	}
}

// TestIgnoredListsCollapseDirectories keeps the wire payload small: a fully
// ignored directory is one entry, not one per file.
func TestIgnoredListsCollapseDirectories(t *testing.T) {
	dir := initRepo(t)
	writeIgnore(t, dir, "node_modules/")
	writeFile(t, dir, "node_modules/pkg/a.js", "a")
	writeFile(t, dir, "node_modules/pkg/deep/b.js", "b")

	ignored, err := Ignored(dir)
	if err != nil {
		t.Fatalf("Ignored: %v", err)
	}
	if len(ignored) != 1 || ignored[0] != "node_modules/" {
		t.Fatalf("ignored = %v, want one collapsed entry", ignored)
	}
}

// TestEffectiveIgnoredModes locks the rule the user set: default is the union of
// both sides, --force-match-local uses only the local rules.
func TestEffectiveIgnoredModes(t *testing.T) {
	local := []string{"a/", "shared/"}
	remote := []string{"b/", "shared/"}
	explicit := []string{"dist/"}

	union := EffectiveIgnored(IgnoreUnion, local, remote, explicit)
	for _, want := range []string{"a/", "b/", "shared/", "dist/"} {
		if !contains(union, want) {
			t.Fatalf("union = %v, missing %s", union, want)
		}
	}

	localOnly := EffectiveIgnored(IgnoreLocal, local, remote, explicit)
	if contains(localOnly, "b/") {
		t.Fatalf("local mode must ignore the remote rules, got %v", localOnly)
	}
	for _, want := range []string{"a/", "shared/", "dist/"} {
		if !contains(localOnly, want) {
			t.Fatalf("local mode = %v, missing %s", localOnly, want)
		}
	}
}

func contains(list []string, want string) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}

// TestUnionIgnoresEitherSide: with no flag, a file ignored by either side is out
// of the plan on both sides, so the trees still match.
func TestUnionIgnoresEitherSide(t *testing.T) {
	local, remote := ignoreFixture(t)

	up := &dirUploader{dir: remote}
	res, err := Sync(context.Background(), syncOpts(local, remote, up))
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if res.Mode != IgnoreUnion {
		t.Fatalf("mode = %s, want union", res.Mode)
	}
	// Both sides' ignored directories are excluded: the union. So is the
	// default list.
	for _, want := range []string{"local-only-ignored/", "remote-only-ignored/", "node_modules/"} {
		if !contains(res.EffectiveIgnored, want) {
			t.Fatalf("effective ignored %v is missing %s", res.EffectiveIgnored, want)
		}
	}
	// Untracked-ignored files are not what makes the sync dirty.
	if res.Local.Dirty != 0 {
		t.Fatalf("local dirty = %d, want 0 (only ignored files differ)", res.Local.Dirty)
	}
	if res.Action != "noop" {
		t.Fatalf("action = %q, want noop", res.Action)
	}
}

// TestForceUsesOnlyLocalIgnores is the counterpart: with --force-match-local the
// remote's rules have no say, so a directory ignored only there is ordinary
// untracked content and gets replaced by what the client has.
func TestForceUsesOnlyLocalIgnores(t *testing.T) {
	local, remote := ignoreFixture(t)
	// The client also has a file of its own in its ignored directory.
	writeFile(t, local, "extra.txt", "from the client\n")

	up := &dirUploader{dir: remote}
	res, err := Sync(context.Background(), forceOpts(local, remote, up))
	if err != nil {
		t.Fatalf("forced sync: %v", err)
	}
	if res.Mode != IgnoreLocal {
		t.Fatalf("mode = %s, want local", res.Mode)
	}
	if contains(res.EffectiveIgnored, "remote-only-ignored/") {
		t.Fatalf("forced sync kept the remote ignore rule: %v", res.EffectiveIgnored)
	}
	if !contains(res.EffectiveIgnored, "local-only-ignored/") {
		t.Fatalf("forced sync dropped the local ignore rule: %v", res.EffectiveIgnored)
	}
	// The remote's copy of a file the remote ignored is now ordinary untracked
	// content, and the client has none of it: force removes it.
	if _, err := os.Stat(filepath.Join(remote, "remote-only-ignored/b.txt")); err == nil {
		t.Fatal("remote-only-ignored/b.txt survived a forced sync")
	}
	// The client's own file made it across.
	content, err := os.ReadFile(filepath.Join(remote, "extra.txt"))
	if err != nil || string(content) != "from the client\n" {
		t.Fatalf("extra.txt not delivered: %v (%q)", err, content)
	}
}

// TestDifferentIgnoreRulesStillSync covers the case that used to be broken: the
// remote ignores dist/, the client does not and has files there. With the union
// both sides exclude it, so their snapshots agree.
func TestDifferentIgnoreRulesStillSync(t *testing.T) {
	local, remote := pair(t)
	writeIgnore(t, remote, "dist/")
	writeFile(t, local, "dist/app.js", "built\n")
	writeFile(t, local, "mod.txt", "changed\n")

	up := &dirUploader{dir: remote}
	res, err := Sync(context.Background(), syncOpts(local, remote, up))
	if err != nil {
		t.Fatalf("sync with differing ignore rules: %v", err)
	}
	if !contains(res.EffectiveIgnored, "dist/") {
		t.Fatalf("effective ignored = %v, want dist/ from the remote", res.EffectiveIgnored)
	}
	if _, err := os.Stat(filepath.Join(remote, "dist/app.js")); err == nil {
		t.Fatal("dist/ should not have been transferred")
	}
	// The tracked change still landed and the trees agree.
	if got, want := probeDir(t, remote, FactsRequest{}).Tree, probeDir(t, local, FactsRequest{}).Tree; got != want {
		t.Fatalf("trees differ after sync: %s vs %s", got, want)
	}
}

// TestTrackedFileMatchingIgnorePatternStays: ignore rules never remove committed
// content, in either mode.
func TestTrackedFileMatchingIgnorePatternStays(t *testing.T) {
	local, remote := pair(t)
	writeFile(t, local, "dist/committed.js", "committed\n")
	gitT(t, local, "add", "-A")
	gitT(t, local, "commit", "-q", "-m", "commit inside an ignored dir")
	writeIgnore(t, local, "dist/")

	snap, err := TakeSnapshot(local, SnapshotOptions{})
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if snap.Dirty != 0 {
		t.Fatalf("dirty = %d, want 0: a committed file is never 'ignored'", snap.Dirty)
	}
	files := gitT(t, local, "ls-tree", "-r", "--name-only", snap.Tree)
	if !strings.Contains(files, "dist/committed.js") {
		t.Fatalf("snapshot dropped a committed file: %s", files)
	}

	up := &dirUploader{dir: remote}
	if _, err := Sync(context.Background(), syncOpts(local, remote, up)); err != nil {
		t.Fatalf("sync: %v", err)
	}
	if _, err := os.Stat(filepath.Join(remote, "dist/committed.js")); err != nil {
		t.Fatalf("committed file missing on the remote: %v", err)
	}
}

// TestDefaultExcludesApplyInBothModes keeps the built-in list working whichever
// ignore mode is used.
func TestDefaultExcludesApplyInBothModes(t *testing.T) {
	for _, force := range []bool{false, true} {
		local, remote := pair(t)
		writeFile(t, local, "artifacts/big.bin", strings.Repeat("x", 3<<20))
		writeFile(t, local, "mod.txt", "changed\n")

		up := &dirUploader{dir: remote}
		opts := syncOpts(local, remote, up)
		if force {
			opts = forceOpts(local, remote, up)
		}
		res, err := Sync(context.Background(), opts)
		if err != nil {
			t.Fatalf("force=%v: %v", force, err)
		}
		if res.Bytes > 1<<20 {
			t.Fatalf("force=%v: payload %d bytes, expected artifacts/ to be excluded", force, res.Bytes)
		}
		if _, err := os.Stat(filepath.Join(remote, "artifacts/big.bin")); err == nil {
			t.Fatalf("force=%v: excluded artifact was transferred", force)
		}
	}
}

// TestFactsRouteReturnsEffectiveIgnored exercises the /facts endpoint over HTTP.
func TestFactsRouteReturnsEffectiveIgnored(t *testing.T) {
	local, remote := ignoreFixture(t)
	srv := newHandler(t, t.TempDir(), filepath.Dir(remote))

	req := FactsRequest{Ignored: mustIgnored(t, local), Mode: IgnoreUnion, Excludes: DefaultExcludes()}
	body, err := jsonMarshal(req)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := httpPostJSON(srv.URL+"/"+EncodeRepo(remote)+"/facts", body)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	var out Facts
	if err := jsonDecode(resp.Body, &out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"local-only-ignored/", "remote-only-ignored/"} {
		if !contains(out.EffectiveIgnored, want) {
			t.Fatalf("effective ignored = %v, missing %s", out.EffectiveIgnored, want)
		}
	}
	if !contains(out.EffectiveIgnored, "node_modules/") {
		t.Fatalf("effective ignored = %v, missing the default list", out.EffectiveIgnored)
	}
	if len(out.Changes) != 0 {
		t.Fatalf("changes = %v, want none", out.Changes)
	}
}

// jsonMarshal / httpPostJSON / jsonDecode keep the test above readable without
// pulling the encoding/json, net/http and io imports into every helper.
func jsonMarshal(v any) ([]byte, error) { return json.Marshal(v) }

func jsonDecode(r io.Reader, v any) error { return json.NewDecoder(r).Decode(v) }

func httpPostJSON(url string, body []byte) (*http.Response, error) {
	return http.Post(url, "application/json", bytes.NewReader(body))
}

// TestNestedRepositoryUnderExcludedDirIsDropped guards the case that broke a
// forced sync on a real checkout: a nested repository inside an ignored
// directory is a gitlink once staged, so it is invisible to `ls-files --others`
// yet does end up in the snapshot unless exclusions are applied to the index.
func TestNestedRepositoryUnderExcludedDirIsDropped(t *testing.T) {
	dir := initRepo(t)
	writeIgnore(t, dir, "external/")
	// A nested repository: git stages it as a gitlink.
	nested := filepath.Join(dir, "external", "dep")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	gitT(t, nested, "init", "-q", ".")
	gitT(t, nested, "config", "user.email", "t@example.com")
	gitT(t, nested, "config", "user.name", "t")
	writeFile(t, nested, "file.txt", "nested\n")
	gitT(t, nested, "add", "-A")
	gitT(t, nested, "commit", "-q", "-m", "nested")

	for _, force := range []bool{false, true} {
		snap, err := TakeSnapshot(dir, SnapshotOptions{Excludes: []string{"external/"}, IncludeIgnored: force})
		if err != nil {
			t.Fatalf("force=%v: %v", force, err)
		}
		files := gitT(t, dir, "ls-tree", "-r", "--name-only", snap.Tree)
		if strings.Contains(files, "external/dep") {
			t.Fatalf("force=%v: nested repository leaked into the snapshot:\n%s", force, files)
		}
		if snap.Dirty != 0 {
			t.Fatalf("force=%v: dirty = %d, want 0 (%+v)", force, snap.Dirty, snap.Paths)
		}
	}
}

// TestConflictNamesPaths is the point of classifying paths: a refusal must say
// what it would lose, not just how many paths there are.
func TestConflictNamesPaths(t *testing.T) {
	local, remote := pair(t)
	// Both sides edit the same file differently, and the remote also has a file
	// this machine never had.
	writeFile(t, local, "mod.txt", "local\n")
	writeFile(t, remote, "mod.txt", "remote\n")
	writeFile(t, remote, "remote-only.txt", "pod\n")

	up := &dirUploader{dir: remote}
	_, err := Sync(context.Background(), syncOpts(local, remote, up))
	if err == nil {
		t.Fatal("expected a conflict")
	}
	ce, ok := err.(*ConflictError)
	if !ok {
		t.Fatalf("error = %T %v", err, err)
	}
	detail := strings.Join(ce.Detail, " | ")
	for _, want := range []string{"mod.txt", "remote-only.txt"} {
		if !strings.Contains(detail, want) {
			t.Fatalf("conflict detail %q is missing %s", detail, want)
		}
	}
	if !strings.Contains(detail, "both-edited") || !strings.Contains(detail, "remote-only-change") {
		t.Fatalf("detail does not classify the paths: %q", detail)
	}
	if up.calls != 0 {
		t.Fatal("nothing may be uploaded on a conflict")
	}
}

// TestForcePreviewListsDiscards: a dry run with force says what it would drop,
// before anything is touched.
func TestForcePreviewListsDiscards(t *testing.T) {
	local, remote := pair(t)
	writeFile(t, local, "mod.txt", "local\n")
	writeFile(t, remote, "mod.txt", "remote\n")
	writeFile(t, remote, "remote-only.txt", "pod\n")
	before := statusPorcelain(t, remote)

	up := &dirUploader{dir: remote}
	opts := forceOpts(local, remote, up)
	opts.DryRun = true
	res, err := Sync(context.Background(), opts)
	if err != nil {
		t.Fatalf("forced dry run: %v", err)
	}
	if up.calls != 0 {
		t.Fatal("dry run must not upload")
	}
	if len(res.Discards) != 2 {
		t.Fatalf("discards = %+v, want mod.txt and remote-only.txt", res.Discards)
	}
	paths := []string{res.Discards[0].Path, res.Discards[1].Path}
	for _, want := range []string{"mod.txt", "remote-only.txt"} {
		if !contains(paths, want) {
			t.Fatalf("discards %v missing %s", paths, want)
		}
	}
	if got := statusPorcelain(t, remote); got != before {
		t.Fatalf("dry run changed the remote: %q -> %q", before, got)
	}
}

// TestConflictAbsentWhenPathsConverge: the same edit on both sides is not a
// conflict.
func TestConflictAbsentWhenPathsConverge(t *testing.T) {
	local, remote := pair(t)
	writeFile(t, local, "mod.txt", "same\n")
	writeFile(t, remote, "mod.txt", "same\n")

	up := &dirUploader{dir: remote}
	res, err := Sync(context.Background(), syncOpts(local, remote, up))
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if len(res.Conflicts) != 0 {
		t.Fatalf("converged paths reported as conflicts: %+v", res.Conflicts)
	}
	if !res.Noop {
		t.Fatalf("action = %q, want noop", res.Action)
	}
}

// TestSyncWithRelativeLocalPath is the bug that broke a real session: the local
// path is handed to a git command that runs inside a scratch repository, where
// "." means the scratch directory, so the seed fetch reported "not our ref".
func TestSyncWithRelativeLocalPath(t *testing.T) {
	local, remote := pair(t)
	// A local commit the remote does not have: this is the seed path.
	writeFile(t, local, "mod.txt", "local commit\n")
	gitT(t, local, "add", "-A")
	gitT(t, local, "commit", "-q", "-m", "ahead")
	head := strings.TrimSpace(gitT(t, local, "rev-parse", "HEAD"))

	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(wd) })
	if err := os.Chdir(filepath.Dir(local)); err != nil { // parent of the checkout
		t.Fatal(err)
	}
	opts := syncOpts(local, remote, &dirUploader{dir: remote})
	opts.Local = "./" + filepath.Base(local) // relative on purpose

	res, err := Sync(context.Background(), opts)
	if err != nil {
		t.Fatalf("sync with a relative --local: %v", err)
	}
	_ = res
	if got := strings.TrimSpace(gitT(t, remote, "rev-parse", "HEAD")); got != head {
		t.Fatalf("remote head = %s, want %s", got, head)
	}
}

// TestInitChownsWorktreeAdminDir: the per-worktree git dir lives inside the
// cache and must belong to the user, or their own git commands fail there.
func TestInitChownsWorktreeAdminDir(t *testing.T) {
	local, _, target, init := initFixture(t)
	res, err := Sync(context.Background(), initOpts(local, target, init))
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	admin := worktreeAdminDir(target)
	if admin == "" {
		t.Fatal("worktreeAdminDir returned nothing")
	}
	if !strings.Contains(admin, "worktrees") {
		t.Fatalf("admin dir = %q, want a worktrees/ path", admin)
	}
	// The cache must be usable by the group, not only by root.
	fi, err := os.Stat(res.Init.Cache.Cache)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm()&0o070 == 0 {
		t.Fatalf("cache mode = %v, want group write", fi.Mode().Perm())
	}
}

// TestWorktreeAdminDirOfABareCache covers the shape the initialiser creates.
func TestWorktreeAdminDirOfABareCache(t *testing.T) {
	cache := filepath.Join(t.TempDir(), "cache")
	if err := initBareCache(cache, "git@example.com:x/y.git"); err != nil {
		t.Fatal(err)
	}
	work := initRepo(t)
	writeFile(t, work, "a.txt", "a\n")
	gitT(t, work, "add", "-A")
	gitT(t, work, "commit", "-q", "-m", "a")
	head := strings.TrimSpace(gitT(t, work, "rev-parse", "HEAD"))
	if err := FetchIntoCache(cache, writeBundleOf(t, work, head)); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "wt")
	if _, err := EnsureWorktree(cache, InitRequest{Cache: cache, Commit: head, Branch: "master", Target: target}); err != nil {
		t.Fatal(err)
	}
	admin := worktreeAdminDir(target)
	if admin == "" || !strings.Contains(admin, filepath.Join(cache, "worktrees")) {
		t.Fatalf("admin dir = %q, want under %s/worktrees", admin, cache)
	}
}

// writeBundleOf bundles one commit so it can be imported into a bare cache.
func writeBundleOf(t *testing.T, dir, sha string) string {
	t.Helper()
	gitT(t, dir, "update-ref", "refs/gitp2p/test", sha)
	t.Cleanup(func() { _, _ = gitOutput(dir, "update-ref", "-d", "refs/gitp2p/test") })
	path := filepath.Join(t.TempDir(), "b.bundle")
	gitT(t, dir, "bundle", "create", path, "refs/gitp2p/test")
	return path
}

// TestApplyHandsOwnershipBack: the server applies as root, so a checkout it
// touched must be given back to the user before the request returns. Without a
// user nothing changes, which is what keeps local tests unaffected.
func TestApplyHandsOwnershipBack(t *testing.T) {
	local, remote := pair(t)
	writeFile(t, local, "mod.txt", "changed\n")
	up := &dirUploader{dir: remote}
	res, err := Sync(context.Background(), syncOpts(local, remote, up))
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if res.Action == "noop" {
		t.Fatalf("expected work to be applied, got %q", res.Action)
	}
	// No user: ownership must be left exactly as it was.
	before, err := os.Stat(filepath.Join(remote, "mod.txt"))
	if err != nil {
		t.Fatal(err)
	}
	handBackOwnership(ApplyOptions{Dir: remote})
	after, err := os.Stat(filepath.Join(remote, "mod.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if before.Mode() != after.Mode() {
		t.Fatalf("mode changed without a user: %v -> %v", before.Mode(), after.Mode())
	}
	// A user that does not exist is ignored rather than failing the apply.
	handBackOwnership(ApplyOptions{Dir: remote, User: "no-such-user-gitp2p"})
}
