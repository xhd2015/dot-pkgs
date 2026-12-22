package gitp2p

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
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
	// A blocked path is classified the way a reader can act on it: an edit made
	// on both sides, and an untracked file only the pod had.
	if !strings.Contains(detail, "both-edited") || !strings.Contains(detail, "untracked") {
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

// TestInitChownsTheCheckoutsGitDir: the checkout is a repository of its own now,
// so its .git lives in the target and must belong to the user with the rest.
func TestInitChownsTheCheckoutsGitDir(t *testing.T) {
	local, _, target, init := initFixture(t)
	res, err := Sync(context.Background(), initOpts(local, target, init))
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	admin := worktreeAdminDir(target)
	if want := filepath.Join(target, ".git"); !samePath(admin, want) {
		t.Fatalf("git dir = %q, want %q", admin, want)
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
	handBackOwnership(ApplyOptions{Dir: remote}, ApplyResult{}, nil)
	after, err := os.Stat(filepath.Join(remote, "mod.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if before.Mode() != after.Mode() {
		t.Fatalf("mode changed without a user: %v -> %v", before.Mode(), after.Mode())
	}
	// A user that does not exist is ignored rather than failing the apply.
	handBackOwnership(ApplyOptions{Dir: remote, User: "no-such-user-gitp2p"}, ApplyResult{}, nil)
}

// TestOwnerRecordedAndEnforced is the collision guard: a worktree remembers which
// checkout synced into it, and a different one is refused — force included.
func TestOwnerRecordedAndEnforced(t *testing.T) {
	local, remote := pair(t)
	up := &dirUploader{dir: remote}
	opts := syncOpts(local, remote, up)
	opts.Claimer = &dirClaimer{dir: remote}
	opts.Source = "/Users/a/src/repo"
	opts.OwnerID = "mac-a"
	opts.Host = "host-a"

	res, err := Sync(context.Background(), opts)
	if err != nil {
		t.Fatalf("first sync: %v", err)
	}
	if res.Owner.Source != "/Users/a/src/repo" {
		t.Fatalf("owner = %+v", res.Owner)
	}

	// The claim is on the worktree's own git dir.
	gitDir, err := AbsGitDir(remote)
	if err != nil {
		t.Fatal(err)
	}
	owner := ReadOwner(gitDir)
	if owner == nil || owner.Source != "/Users/a/src/repo" || owner.OwnerID != "mac-a" || owner.Host != "host-a" {
		t.Fatalf("recorded owner = %+v", owner)
	}

	// Same checkout again: fine.
	if _, err := Sync(context.Background(), opts); err != nil {
		t.Fatalf("second sync from the same checkout: %v", err)
	}

	// Another checkout, same machine: refused, and the remote is untouched.
	before := statusPorcelain(t, remote)
	other := syncOpts(local, remote, &dirUploader{dir: remote})
	other.Claimer = &dirClaimer{dir: remote}
	other.Source = "/Users/a/src/other"
	other.OwnerID = "mac-a"
	other.Host = "host-a"
	other.Force = true // force must not bypass the claim
	_, err = Sync(context.Background(), other)
	me, ok := err.(*MappingError)
	if !ok {
		t.Fatalf("error = %T %v, want *MappingError", err, err)
	}
	if me.Owner.Source != "/Users/a/src/repo" || me.This.Source != "/Users/a/src/other" {
		t.Fatalf("mapping error = %+v", me)
	}
	if got := statusPorcelain(t, remote); got != before {
		t.Fatalf("remote changed on a mapping conflict: %q -> %q", before, got)
	}

	// Same path from another machine: also refused.
	otherHost := syncOpts(local, remote, &dirUploader{dir: remote})
	otherHost.Claimer = &dirClaimer{dir: remote}
	otherHost.Source = "/Users/a/src/repo"
	otherHost.OwnerID = "mac-b"
	otherHost.Host = "host-a"
	if _, err := Sync(context.Background(), otherHost); err == nil {
		t.Fatal("a different host must not take over the worktree")
	}
}

// TestOwnerRecordedOnTheRemoteByTheServer: the record is written server-side, so
// a client that never checks still cannot clobber another checkout.
func TestOwnerRecordedOnTheRemoteByTheServer(t *testing.T) {
	local, remote := pair(t)
	srv := newHandler(t, filepath.Dir(remote))
	// The real handler builds a bundle, so drive it through the same pieces Sync
	// uses: address the server with a SyncRequest carrying the identity.
	body, target, snapshot := syncRequest(t, local, remote)
	req := SyncRequest{Repo: remote, Target: target, Snapshot: snapshot,
		Ignored: DefaultExcludes(), Source: "/Users/a/src/repo", OwnerID: "mac-a", Host: "host-a"}
	res, out := postSync(t, srv.URL, remote, body, req)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status = %d body = %s", res.StatusCode, out)
	}
	gitDir, err := AbsGitDir(remote)
	if err != nil {
		t.Fatal(err)
	}
	if owner := ReadOwner(gitDir); owner == nil || owner.Source != "/Users/a/src/repo" || owner.OwnerID != "mac-a" {
		t.Fatalf("owner = %+v", owner)
	}
	// A second request from another checkout is refused with the owner details.
	writeFile(t, local, "mod.txt", "another checkout would send this\n")
	body2, target2, snapshot2 := syncRequest(t, local, remote)
	req2 := SyncRequest{Repo: remote, Target: target2, Snapshot: snapshot2,
		Ignored: DefaultExcludes(), Source: "/Users/a/src/other", OwnerID: "mac-a", Host: "host-a"}
	res2, out2 := postSync(t, srv.URL, remote, body2, req2)
	if res2.StatusCode != http.StatusConflict {
		t.Fatalf("status = %d body = %s, want 409", res2.StatusCode, out2)
	}
	if !strings.Contains(out2, "/Users/a/src/repo") {
		t.Fatalf("409 body does not name the owner: %s", out2)
	}
}

// TestFactsReportTheOwner: status can tell who holds a worktree without syncing.
func TestFactsReportTheOwner(t *testing.T) {
	local, remote := pair(t)
	if got := probeDir(t, remote, FactsRequest{Mode: IgnoreUnion}); got.Mapping != nil {
		t.Fatalf("a fresh clone reported an owner: %+v", got.Mapping)
	}
	gitDir, err := AbsGitDir(remote)
	if err != nil {
		t.Fatal(err)
	}
	if err := WriteOwner(gitDir, Owner{Source: "/Users/a/src/repo", OwnerID: "mac-a", Host: "host-a", User: "modern-go"}); err != nil {
		t.Fatal(err)
	}
	got := probeDir(t, remote, FactsRequest{Mode: IgnoreUnion})
	if got.Mapping == nil || got.Mapping.Source != "/Users/a/src/repo" || got.Mapping.OwnerID != "mac-a" || got.Mapping.Host != "host-a" {
		t.Fatalf("facts mapping = %+v", got.Mapping)
	}
	if got.GitDir == "" {
		t.Fatal("facts did not report the git dir")
	}
	_ = local
}

// TestToplevelIsTheWorktreeRoot: one checkout per worktree is what keeps two
// agents apart, so --local has to resolve to the worktree, not the repository.
func TestToplevelIsTheWorktreeRoot(t *testing.T) {
	local, _ := pair(t)
	top, err := Toplevel(local)
	if err != nil {
		t.Fatal(err)
	}
	if want, _ := filepath.EvalSymlinks(local); top != want {
		t.Fatalf("Toplevel = %q, want %q", top, want)
	}
	sub := filepath.Join(local, "nested", "deep")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	top2, err := Toplevel(sub)
	if err != nil {
		t.Fatal(err)
	}
	if top2 != top {
		t.Fatalf("Toplevel(sub) = %q, want %q", top2, top)
	}
	// A second worktree of the same repository is a different checkout.
	other := filepath.Join(t.TempDir(), "wt")
	gitT(t, local, "worktree", "add", "-q", other, "HEAD")
	topOther, err := Toplevel(other)
	if err != nil {
		t.Fatal(err)
	}
	if topOther == top {
		t.Fatal("two worktrees must not share a toplevel")
	}
	// Outside any checkout it is an error, not a silent fallback.
	if _, err := Toplevel(t.TempDir()); err == nil {
		t.Fatal("expected an error outside a git checkout")
	}
}

// TestOwnerMatches covers the small rules of the comparison.
func TestOwnerMatches(t *testing.T) {
	o := &Owner{Source: "/a", OwnerID: "mac-a", Host: "h1"}
	if !o.Matches("/a", "mac-a", "h1") {
		t.Fatal("same source and owner_id must match")
	}
	if !o.Matches("/a", "mac-a", "h2") {
		t.Fatal("owner_id decides and a different host must still match")
	}
	if o.Matches("/b", "mac-a", "h1") {
		t.Fatal("different source must not match")
	}
	if o.Matches("/a", "mac-b", "h1") {
		t.Fatal("different owner_id must not match")
	}
	// A record from before hosts were recorded still matches on the path.
	legacy := &Owner{Source: "/a"}
	if !legacy.Matches("/a", "h2", "") {
		t.Fatal("a record without a host must match on the path")
	}
	legacyHost := &Owner{Source: "/a", Host: "h1"}
	if !legacyHost.Matches("/a", "", "h1") {
		t.Fatal("a legacy record must match the same host")
	}
	if legacyHost.Matches("/a", "", "h2") {
		t.Fatal("a legacy record must reject a different host")
	}
	if !legacyHost.Matches("/a", "mac-a", "h1") {
		t.Fatal("a legacy record without owner_id falls back to host")
	}
	var none *Owner
	if !none.Matches("/anything", "mac-a", "h") {
		t.Fatal("no record means free")
	}
}

// TestClaimEndpoint: /claim records the owner, and a different checkout gets 409
// with the details — the same contract the sync endpoint enforces.
func TestClaimEndpoint(t *testing.T) {
	local, remote := pair(t)
	srv := newHandler(t, filepath.Dir(remote))

	post := func(source, ownerID, host string) (int, string) {
		body, err := json.Marshal(map[string]string{"source": source, "owner_id": ownerID, "host": host})
		if err != nil {
			t.Fatal(err)
		}
		resp, err := httpPostJSON(srv.URL+"/api/gitp2p/"+EncodeRepo(remote)+"/claim", body)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		out, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(out)
	}

	if code, out := post("/Users/a/src/repo", "mac-a", "host-a"); code != http.StatusOK {
		t.Fatalf("claim = %d %s", code, out)
	}
	gitDir, err := AbsGitDir(remote)
	if err != nil {
		t.Fatal(err)
	}
	if owner := ReadOwner(gitDir); owner == nil || owner.Source != "/Users/a/src/repo" || owner.OwnerID != "mac-a" || owner.Host != "host-a" {
		t.Fatalf("owner = %+v", owner)
	}
	// Same checkout again is a no-op, not an error.
	if code, out := post("/Users/a/src/repo", "mac-a", "host-a"); code != http.StatusOK {
		t.Fatalf("re-claim = %d %s", code, out)
	}
	// Another checkout is refused and the record is untouched.
	code, out := post("/Users/a/src/other", "mac-a", "host-a")
	if code != http.StatusConflict {
		t.Fatalf("claim by another checkout = %d %s, want 409", code, out)
	}
	if !strings.Contains(out, "/Users/a/src/repo") {
		t.Fatalf("409 body must name the owner: %s", out)
	}
	if owner := ReadOwner(gitDir); owner.Source != "/Users/a/src/repo" {
		t.Fatalf("owner changed: %+v", owner)
	}
	// Same checkout path with a different owner_id is refused.
	code, out = post("/Users/a/src/repo", "mac-b", "host-a")
	if code != http.StatusConflict {
		t.Fatalf("claim by another owner_id = %d %s, want 409", code, out)
	}
	_ = local
}

// TestClaimNeedsASource keeps the endpoint honest.
func TestClaimNeedsASource(t *testing.T) {
	_, remote := pair(t)
	srv := newHandler(t, filepath.Dir(remote))
	resp, err := httpPostJSON(srv.URL+"/api/gitp2p/"+EncodeRepo(remote)+"/claim", []byte(`{"host":"h"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", resp.StatusCode)
	}
}

// TestMappingConflictAnswersWithTheGitDir: the 409 body must name the worktree's
// git directory, or the hint can only guess where the record lives.
func TestMappingConflictAnswersWithTheGitDir(t *testing.T) {
	_, remote := pair(t)
	srv := newHandler(t, filepath.Dir(remote))
	gitDir, err := AbsGitDir(remote)
	if err != nil {
		t.Fatal(err)
	}
	if err := WriteOwner(gitDir, Owner{Source: "/Users/a/src/repo", OwnerID: "mac-a", Host: "host-a"}); err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]string{"source": "/Users/a/src/other", "owner_id": "mac-a", "host": "host-a"})
	resp, err := httpPostJSON(srv.URL+"/api/gitp2p/"+EncodeRepo(remote)+"/claim", body)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("status = %d %s", resp.StatusCode, raw)
	}
	var out struct {
		GitDir string `json:"git_dir"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if out.GitDir != gitDir {
		t.Fatalf("git_dir = %q, want %q", out.GitDir, gitDir)
	}
}

// factsWithOwner answers like a server whose worktree is claimed by someone else,
// without that record living on this machine's filesystem: exactly the shape a
// real client sees, where the git dir is a path only the server can read.
type factsWithOwner struct {
	inner  FactsProvider
	owner  *Owner
	gitDir string
}

func (f factsWithOwner) Facts(ctx context.Context, remotePath string, req FactsRequest) (Facts, error) {
	got, err := f.inner.Facts(ctx, remotePath, req)
	if err != nil {
		return got, err
	}
	got.Mapping = f.owner
	got.GitDir = f.gitDir
	return got, nil
}

// TestSyncRefusesAnOwnerReportedByTheServer: the client must not need the remote
// git dir on its own disk to notice that the worktree belongs to another checkout.
func TestSyncRefusesAnOwnerReportedByTheServer(t *testing.T) {
	local, remote := pair(t)
	up := &dirUploader{dir: remote}
	opts := syncOpts(local, remote, up)
	opts.Source = "/Users/me/other"
	opts.OwnerID = "mac-a"
	opts.Host = "host-a"
	opts.Facts = factsWithOwner{
		inner:  fakeFacts{dir: remote},
		owner:  &Owner{Source: "/Users/them/repo", OwnerID: "mac-b", Host: "host-b", RecordedAt: "2026-12-15T19:02:11+08:00"},
		gitDir: "/work/repos/x/worktrees/y", // a path that does not exist here
	}
	writeFile(t, local, "mod.txt", "changed\n")

	_, err := Sync(context.Background(), opts)
	me, ok := err.(*MappingError)
	if !ok {
		t.Fatalf("error = %T %v, want *MappingError", err, err)
	}
	if me.Owner.Source != "/Users/them/repo" || me.This.Source != "/Users/me/other" {
		t.Fatalf("mapping error = %+v", me)
	}
	if me.GitDir == "" {
		t.Fatal("the error must carry the server-side git dir for the hint")
	}
	if up.calls != 0 {
		t.Fatal("nothing may be uploaded when the worktree belongs to another checkout")
	}
}

// TestNestedParentWorktree is the workspace case: a child checkout is already
// there, the parent is created over it — without moving the child anywhere else.
func TestNestedParentWorktree(t *testing.T) {
	parentCache := initBareCacheWithCommit(t)
	commit := strings.TrimSpace(gitT(t, parentCache, "rev-parse", "master"))

	target := filepath.Join(t.TempDir(), "ws")
	if err := os.MkdirAll(filepath.Join(target, "external"), 0o755); err != nil {
		t.Fatal(err)
	}
	// A child checkout already living inside the would-be parent.
	childCache := initBareCacheWithCommit(t)
	childTarget := filepath.Join(target, "external", "dep")
	if _, err := EnsureWorktree(childCache, InitRequest{Cache: childCache, Commit: strings.TrimSpace(gitT(t, childCache, "rev-parse", "master")), Target: childTarget}); err != nil {
		t.Fatalf("child worktree: %v", err)
	}

	res, err := EnsureWorktree(parentCache, InitRequest{Cache: parentCache, Commit: commit, Target: target})
	if err != nil {
		t.Fatalf("parent worktree over a nested child: %v", err)
	}
	if !res.Created {
		t.Fatal("the parent worktree was not created")
	}
	// The parent is a checkout with a clean tree, and the child survived.
	if !isCheckout(target) {
		t.Fatal("parent target is not a checkout")
	}
	if got := strings.TrimSpace(gitT(t, target, "rev-parse", "HEAD")); got != commit {
		t.Fatalf("parent HEAD = %s, want %s", got, commit)
	}
	if out := strings.TrimSpace(gitT(t, target, "status", "--porcelain")); out != "" {
		t.Fatalf("parent working tree is not clean:\n%s", out)
	}
	if !isCheckout(childTarget) {
		t.Fatal("the nested child was lost")
	}
	if got := strings.TrimSpace(gitT(t, childTarget, "rev-parse", "HEAD")); got != strings.TrimSpace(gitT(t, childCache, "rev-parse", "master")) {
		t.Fatalf("child HEAD = %s", got)
	}
	// Nothing temporary is left behind.
	siblings, _ := os.ReadDir(filepath.Dir(target))
	for _, e := range siblings {
		if strings.Contains(e.Name(), nestNewPrefix) || strings.Contains(e.Name(), nestOldSuffix) {
			t.Fatalf("temporary directory left behind: %s", e.Name())
		}
	}
	// The parent repository does not see the child as untracked content.
	if out := strings.TrimSpace(gitT(t, target, "status", "--porcelain", "--ignored=no")); out != "" {
		t.Fatalf("catches-all status should stay clean:\n%s", out)
	}
}

// TestNestedParentThenChild is the other order: the parent exists first and the
// child is created inside it.
func TestNestedParentThenChild(t *testing.T) {
	parentCache := initBareCacheWithCommit(t)
	target := filepath.Join(t.TempDir(), "ws")
	if _, err := EnsureWorktree(parentCache, InitRequest{Cache: parentCache, Commit: strings.TrimSpace(gitT(t, parentCache, "rev-parse", "master")), Target: target}); err != nil {
		t.Fatalf("parent: %v", err)
	}
	childCache := initBareCacheWithCommit(t)
	childTarget := filepath.Join(target, "external", "dep")
	if _, err := EnsureWorktree(childCache, InitRequest{Cache: childCache, Commit: strings.TrimSpace(gitT(t, childCache, "rev-parse", "master")), Target: childTarget}); err != nil {
		t.Fatalf("child inside the parent: %v", err)
	}
	if !isCheckout(childTarget) {
		t.Fatal("child is not a checkout")
	}
	if !isCheckout(target) {
		t.Fatal("parent disappeared")
	}
}

// TestNestedRefusesForeignContent: our files are never merged into a directory
// that holds the user's own data.
func TestNestedRefusesForeignContent(t *testing.T) {
	parentCache := initBareCacheWithCommit(t)
	target := filepath.Join(t.TempDir(), "ws")
	if err := os.MkdirAll(filepath.Join(target, "external"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, target, "notes.txt", "mine\n")
	writeFile(t, target, "external/keep.txt", "mine too\n")

	_, err := EnsureWorktree(parentCache, InitRequest{Cache: parentCache, Commit: strings.TrimSpace(gitT(t, parentCache, "rev-parse", "master")), Target: target})
	if err == nil {
		t.Fatal("expected a refusal")
	}
	if !strings.Contains(err.Error(), "not a git checkout") {
		t.Fatalf("error = %v", err)
	}
	if got, _ := os.ReadFile(filepath.Join(target, "notes.txt")); string(got) != "mine\n" {
		t.Fatalf("user data was touched: %q", got)
	}
}

// TestNestedTempPathsDoNotOverlap pins the invariant the merge depends on.
func TestNestedTempPathsDoNotOverlap(t *testing.T) {
	target := filepath.Join(t.TempDir(), "ai")
	tmpNew, oldDir, err := nestPaths(target)
	if err != nil {
		t.Fatal(err)
	}
	if overlaps(tmpNew, oldDir) || overlaps(tmpNew, target) || overlaps(oldDir, target) {
		t.Fatalf("temporary paths overlap: new=%s old=%s target=%s", tmpNew, oldDir, target)
	}
	if filepath.Dir(tmpNew) != filepath.Dir(target) || filepath.Dir(oldDir) != filepath.Dir(target) {
		t.Fatalf("temporary directories must sit beside the target: %s %s", tmpNew, oldDir)
	}
}

// TestRecoverNestedFinishesAnInterruptedNesting: children left in the old
// directory are moved back, so a crash between steps heals on the next run.
func TestRecoverNestedFinishesAnInterruptedNesting(t *testing.T) {
	parentCache := initBareCacheWithCommit(t)
	target := filepath.Join(t.TempDir(), "ws")
	if _, err := EnsureWorktree(parentCache, InitRequest{Cache: parentCache, Commit: strings.TrimSpace(gitT(t, parentCache, "rev-parse", "master")), Target: target}); err != nil {
		t.Fatal(err)
	}
	// Simulate the interrupted state: the child sits in a .gitp2p-old-* sibling.
	oldDir := target + nestOldSuffix + "deadbeef"
	if err := os.MkdirAll(filepath.Join(oldDir, "external"), 0o755); err != nil {
		t.Fatal(err)
	}
	childCache := initBareCacheWithCommit(t)
	stray := filepath.Join(oldDir, "external", "dep")
	if _, err := EnsureWorktree(childCache, InitRequest{Cache: childCache, Commit: strings.TrimSpace(gitT(t, childCache, "rev-parse", "master")), Target: stray}); err != nil {
		t.Fatal(err)
	}

	restored := RecoverNested(target)
	if len(restored) != 1 || restored[0] != "external/dep/" {
		t.Fatalf("restored = %v", restored)
	}
	if !isCheckout(filepath.Join(target, "external", "dep")) {
		t.Fatal("the child was not moved back")
	}
	if _, err := os.Stat(oldDir); !os.IsNotExist(err) {
		t.Fatalf("the temporary directory survived: %v", err)
	}
}

// TestNestedCheckoutIsExcludedFromTheParentSnapshot: the parent must not carry
// another checkout's files, even when it does not gitignore that directory.
func TestNestedCheckoutIsExcludedFromTheParentSnapshot(t *testing.T) {
	local, remote := pair(t)
	// A nested clone that the parent's .gitignore does not mention.
	child := filepath.Join(local, "external", "dep")
	gitT(t, local, "clone", "-q", local, child)

	ignored, err := Ignored(local)
	if err != nil {
		t.Fatal(err)
	}
	if !contains(ignored, "external/dep/") {
		t.Fatalf("nested checkout missing from the exclude list: %v", ignored)
	}

	res, err := Sync(context.Background(), syncOpts(local, remote, &dirUploader{dir: remote}))
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	files := gitT(t, local, "ls-tree", "-r", "--name-only", res.Local.Tree)
	if strings.Contains(files, "external/dep") {
		t.Fatalf("the parent snapshot shipped the nested checkout:\n%s", files)
	}
}

// TestNestedParentWithNestedIgnore keeps the older, gitignored case working.
func TestNestedParentWithNestedIgnore(t *testing.T) {
	parentCache := initBareCacheWithCommit(t)
	commit := strings.TrimSpace(gitT(t, parentCache, "rev-parse", "master"))
	target := filepath.Join(t.TempDir(), "ws")
	if err := os.MkdirAll(filepath.Join(target, "external"), 0o755); err != nil {
		t.Fatal(err)
	}
	childCache := initBareCacheWithCommit(t)
	if _, err := EnsureWorktree(childCache, InitRequest{Cache: childCache, Commit: strings.TrimSpace(gitT(t, childCache, "rev-parse", "master")), Target: filepath.Join(target, "external", "dep")}); err != nil {
		t.Fatal(err)
	}
	if _, err := EnsureWorktree(parentCache, InitRequest{Cache: parentCache, Commit: commit, Target: target}); err != nil {
		t.Fatalf("parent over ignored child: %v", err)
	}
	// Every file under target belongs to the child or to the parent's own tree.
	entries, _ := os.ReadDir(target)
	if len(entries) == 0 {
		t.Fatal("parent is empty")
	}
}

// initBareCacheWithCommit makes a bare cache holding one commit (a file and a
// .gitignore that ignores external/, like the real workspace repository).
func initBareCacheWithCommit(t *testing.T) string {
	t.Helper()
	src := initRepo(t)
	writeFile(t, src, "keep.txt", "keep\n")
	writeFile(t, src, ".gitignore", "external/\n")
	gitT(t, src, "add", "-A")
	gitT(t, src, "commit", "-q", "-m", "content")
	cache := filepath.Join(t.TempDir(), "cache.git")
	if err := initBareCache(cache, "git@example.com:x/ws.git"); err != nil {
		t.Fatal(err)
	}
	head := strings.TrimSpace(gitT(t, src, "rev-parse", "HEAD"))
	if err := FetchIntoCache(cache, writeBundleOf(t, src, head), nil); err != nil {
		t.Fatal(err)
	}
	gitT(t, cache, "update-ref", "refs/heads/master", head)
	gitT(t, cache, "symbolic-ref", "HEAD", "refs/heads/master")
	return cache
}

// TestSyncCreatesParentOverNestedChildren is the end-to-end nesting case: the
// target holds a child checkout, a forced sync turns it into the parent without
// disturbing the child.
func TestSyncCreatesParentOverNestedChildren(t *testing.T) {
	local, remote := pair(t)
	// The remote is not a checkout but a directory holding one.
	parentTarget := filepath.Join(t.TempDir(), "ws")
	if err := os.MkdirAll(parentTarget, 0o755); err != nil {
		t.Fatal(err)
	}
	base, err := os.MkdirTemp(t.TempDir(), "clone-")
	if err != nil {
		t.Fatal(err)
	}
	gitT(t, local, "clone", "-q", local, base)

	// Facts for a not-a-checkout path, an initialiser that creates worktrees of
	// the local repository's commit.
	opts := SyncOptions{
		Local:    local,
		Remote:   parentTarget,
		Facts:    fakeFacts{dir: parentTarget},
		Fetcher:  localFetcher{dir: parentTarget},
		Uploader: &dirUploader{dir: parentTarget},
		Force:    true,
	}
	init := &nestTestInitializer{t: t, source: local, gitDir: remote}
	opts.Initializer = init
	writeFile(t, local, "mod.txt", "changed\n")

	// Seed the target with a nested checkout, as a real workspace has.
	child := filepath.Join(parentTarget, "external", "dep")
	if err := os.MkdirAll(filepath.Dir(child), 0o755); err != nil {
		t.Fatal(err)
	}
	gitT(t, local, "clone", "-q", local, child)

	res, err := Sync(context.Background(), opts)
	if err != nil {
		t.Fatalf("sync over a nested directory: %v", err)
	}
	if res.Init == nil {
		t.Fatal("no init report: the parent worktree was not created")
	}
	if !isCheckout(parentTarget) {
		t.Fatal("the parent is not a checkout")
	}
	if !isCheckout(child) {
		t.Fatal("the nested child was lost")
	}
}

// nestTestInitializer creates a worktree of source at the requested target, which
// is what the server's /init does; the cache is a plain repository beside it.
type nestTestInitializer struct {
	t      *testing.T
	source string
	gitDir string
}

func (n *nestTestInitializer) LookupCache(ctx context.Context, req CacheRequest) (CacheInfo, error) {
	return CacheInfo{Cache: n.source, HasCommit: true}, nil
}

func (n *nestTestInitializer) PushCache(ctx context.Context, cache string, bundle []byte, shallow []string) error {
	return nil
}

func (n *nestTestInitializer) InitWorktree(ctx context.Context, req InitRequest) (InitResult, error) {
	return EnsureWorktree(n.source, req)
}

// TestRecoverNestedPrunesTheTemporaryRegistration: a leftover ".gitp2p-new-*"
// directory is removed and its worktree registration pruned, so the cache does
// not keep listing a checkout that no longer exists.
func TestRecoverNestedPrunesTheTemporaryRegistration(t *testing.T) {
	parentCache := initBareCacheWithCommit(t)
	target := filepath.Join(t.TempDir(), "ws")
	head := strings.TrimSpace(gitT(t, parentCache, "rev-parse", "master"))
	tmpNew := filepath.Join(filepath.Dir(target), nestNewPrefix+"cafe1234")
	if _, err := EnsureWorktree(parentCache, InitRequest{Cache: parentCache, Commit: head, Target: tmpNew}); err != nil {
		t.Fatal(err)
	}

	if _, err := EnsureWorktree(parentCache, InitRequest{Cache: parentCache, Commit: head, Target: target}); err != nil {
		t.Fatalf("ensure target: %v", err)
	}
	if _, err := os.Stat(tmpNew); !os.IsNotExist(err) {
		t.Fatalf("the leftover temporary checkout survived: %v", err)
	}
	if list := gitT(t, parentCache, "worktree", "list"); strings.Contains(list, nestNewPrefix) {
		t.Fatalf("a stale temporary worktree is still registered:\n%s", list)
	}
}

// TestNestedCheckoutsDepthAndSkips pins the scan the fan-out relies on: depth 4
// finds deep checkouts, deeper ones are out of reach, and the trees that hold no
// checkout of ours are not walked.
func TestNestedCheckoutsDepthAndSkips(t *testing.T) {
	root := initRepo(t)
	mkCheckout := func(rel string) {
		t.Helper()
		dir := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		gitT(t, dir, "init", "-q", ".")
	}
	mkCheckout("a/b/dep1")         // depth 3
	mkCheckout("x/y/z/w/dep2")     // depth 5: out of reach
	mkCheckout("node_modules/pkg") // skipped tree
	mkCheckout("vendor/lib")       // skipped tree

	got := NestedCheckouts(root, NestScanDepth)
	if len(got) != 1 || got[0] != "a/b/dep1/" {
		t.Fatalf("NestedCheckouts = %v, want [a/b/dep1/]", got)
	}
	if deeper := NestedCheckouts(root, 6); len(deeper) != 2 {
		t.Fatalf("depth 6 = %v, want both", deeper)
	}
	// The root itself is never one of its own children.
	for _, p := range got {
		if strings.Trim(p, "/") == "" {
			t.Fatalf("the root leaked into the scan: %v", got)
		}
	}
}

// TestUntrackedNestedCheckoutsSkipsGitlinks: a submodule is content of the parent
// (a tracked gitlink), not an independent checkout to fan out to.
func TestUntrackedNestedCheckoutsSkipsGitlinks(t *testing.T) {
	root := initRepo(t)
	// A tracked gitlink at external/sub (what a submodule looks like in the index).
	sub := filepath.Join(root, "external", "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	gitT(t, sub, "init", "-q", ".")
	writeFile(t, sub, "f.txt", "f\n")
	gitT(t, sub, "config", "user.email", "t@example.com")
	gitT(t, sub, "config", "user.name", "t")
	gitT(t, sub, "add", "-A")
	gitT(t, sub, "commit", "-q", "-m", "sub")
	gitT(t, root, "add", "-A") // records the gitlink
	gitT(t, root, "commit", "-q", "-m", "with gitlink")

	// An untracked checkout beside it is a real nested checkout.
	other := filepath.Join(root, "external", "other")
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}
	gitT(t, other, "init", "-q", ".")

	got := UntrackedNestedCheckouts(root, NestScanDepth)
	if len(got) != 1 || got[0] != "external/other/" {
		t.Fatalf("untracked nested = %v, want only external/other/", got)
	}
	// Both are still visible to the raw scan.
	if all := NestedCheckouts(root, NestScanDepth); len(all) != 2 {
		t.Fatalf("all nested = %v, want two", all)
	}
}

// TestCacheBundleSkipsUnknownPrerequisites: the cache reports its refs as bundle
// prerequisites, but a ref this checkout does not have is a "bad object" for
// `git bundle create` — and a ref from another history says nothing about what is
// missing here.
func TestCacheBundleSkipsUnknownPrerequisites(t *testing.T) {
	local, _ := pair(t)
	head := strings.TrimSpace(gitT(t, local, "rev-parse", "HEAD"))
	// One known tip, one the local repository has never seen.
	unknown := strings.Repeat("ab", 20)
	// A prerequisite the local repository knows covers head: nothing to send, and
	// an empty bundle is reported as an empty payload, not an error.
	_, size, err := cacheBundle(local, head, []string{head, unknown}, t.TempDir())
	if err != nil {
		t.Fatalf("cacheBundle with an unknown prerequisite: %v", err)
	}
	if size != 0 {
		t.Fatalf("nothing new should travel, got %d bytes", size)
	}
	// With no prerequisites the whole history travels.
	path2, size2, err := cacheBundle(local, head, nil, t.TempDir())
	if err != nil {
		t.Fatalf("cacheBundle without prerequisites: %v", err)
	}
	if _, err := os.Stat(path2); err != nil || size2 == 0 {
		t.Fatalf("a full bundle must exist: %v size=%d", err, size2)
	}
}

// TestSyncFromShallowCheckout: a shallow clone has a truncated history, and
// fetching its commits into the scratch repository used to fail silently
// ("shallow roots are not allowed to be updated"), which surfaced as
// `create bundle: fatal: ambiguous argument 'refs/gitp2p/snap'`.
func TestSyncFromShallowCheckout(t *testing.T) {
	local, remote := pair(t)
	// Rebuild the local side as a shallow clone of its own history: same content,
	// truncated ancestry.
	shallow := filepath.Join(t.TempDir(), "shallow")
	gitT(t, filepath.Dir(shallow), "clone", "-q", "--depth", "1", "file://"+local, shallow)
	gitT(t, shallow, "config", "user.email", "t@example.com")
	gitT(t, shallow, "config", "user.name", "t")
	gitT(t, shallow, "config", "core.hooksPath", filepath.Join(t.TempDir()))
	if got := strings.TrimSpace(gitT(t, shallow, "rev-parse", "--is-shallow-repository")); got != "true" {
		t.Skipf("setup did not produce a shallow clone: %s", got)
	}

	// A local commit on top of the shallow window: this is the seed path.
	writeFile(t, shallow, "mod.txt", "shallow edit\n")
	writeFile(t, shallow, "added.txt", "new\n")
	gitT(t, shallow, "add", "-A")
	gitT(t, shallow, "commit", "-q", "-m", "shallow commit")
	head := strings.TrimSpace(gitT(t, shallow, "rev-parse", "HEAD"))

	up := &dirUploader{dir: remote}
	res, err := Sync(context.Background(), syncOpts(shallow, remote, up))
	if err != nil {
		t.Fatalf("sync from a shallow checkout: %v", err)
	}
	if res.Action == "noop" {
		t.Fatalf("nothing was applied: %+v", res)
	}
	if got := strings.TrimSpace(gitT(t, remote, "rev-parse", "HEAD")); got != head {
		t.Fatalf("remote HEAD = %s, want %s", got, head)
	}
	if got := readFile(t, remote, "mod.txt"); got != "shallow edit\n" {
		t.Fatalf("remote content = %q", got)
	}
}

// TestSyncFromShallowIntoMissingPath covers the first sync (init) from a shallow
// checkout: the cache bundle is built inside the shallow repository itself.
func TestSyncFromShallowIntoMissingPath(t *testing.T) {
	local, _ := pair(t)
	shallow := filepath.Join(t.TempDir(), "shallow")
	gitT(t, filepath.Dir(shallow), "clone", "-q", "--depth", "1", "file://"+local, shallow)
	if got := strings.TrimSpace(gitT(t, shallow, "rev-parse", "--is-shallow-repository")); got != "true" {
		t.Skipf("setup did not produce a shallow clone: %s", got)
	}
	gitT(t, shallow, "remote", "set-url", "origin", "git@github.com:xhd2015/shallow-demo.git")
	writeFile(t, shallow, "mod.txt", "from shallow\n")

	target := filepath.Join(t.TempDir(), "ws", "shallow-demo")
	init := &dirInitializer{cacheRoot: filepath.Join(t.TempDir(), "repos")}
	if err := os.MkdirAll(init.cacheRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	opts := SyncOptions{
		Local: shallow, Remote: target,
		Facts: fakeFacts{dir: target}, Fetcher: localFetcher{dir: target},
		Uploader: &dirUploader{dir: target}, Initializer: init, Force: true,
	}
	res, err := Sync(context.Background(), opts)
	if err != nil {
		t.Fatalf("first sync from a shallow checkout: %v", err)
	}
	if res.Init == nil || !res.Init.Cache.Created {
		t.Fatalf("init report = %+v", res.Init)
	}
	if got := readFile(t, target, "mod.txt"); got != "from shallow\n" {
		t.Fatalf("remote content = %q", got)
	}
}

// TestForceStagesOnlyIgnoredNotExcluded: a forced snapshot must include what this
// checkout ignores but the shared exclusion set does not (the other side's rules
// replace ours), while staying fast by not hashing the rest.
func TestForceStagesOnlyIgnoredNotExcluded(t *testing.T) {
	dir := initRepo(t)
	writeIgnore(t, dir, "dist/\nbuild/\n")
	writeFile(t, dir, "dist/a.js", "a\n")
	writeFile(t, dir, "build/b.txt", "b\n")
	writeFile(t, dir, "keep.txt", "k\n")
	gitT(t, dir, "add", "-A")
	gitT(t, dir, "commit", "-q", "-m", "base")
	writeFile(t, dir, "dist/a.js", "a2\n")
	writeFile(t, dir, "build/b.txt", "b2\n")

	// Excluded set: only build/. dist/ is ignored here but belongs to the other
	// side's rules, so a forced snapshot has to carry it.
	snap, err := TakeSnapshot(dir, SnapshotOptions{
		Excludes:       []string{"build/"},
		IncludeIgnored: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	files := gitT(t, dir, "ls-tree", "-r", "--name-only", snap.Tree)
	if !strings.Contains(files, "dist/a.js") {
		t.Fatalf("forced snapshot missing the ignored-but-not-excluded file:\n%s", files)
	}
	if strings.Contains(files, "build/b.txt") {
		t.Fatalf("excluded file leaked into the snapshot:\n%s", files)
	}

	// With dist/ excluded too, nothing ignored is staged — the fast path.
	snap2, err := TakeSnapshot(dir, SnapshotOptions{
		Excludes:       []string{"build/", "dist/"},
		IncludeIgnored: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	files2 := gitT(t, dir, "ls-tree", "-r", "--name-only", snap2.Tree)
	if strings.Contains(files2, "dist/a.js") || strings.Contains(files2, "build/b.txt") {
		t.Fatalf("excluded files leaked:\n%s", files2)
	}
	if snap2.Tree == "" {
		t.Fatal("no tree")
	}
}

// TestSeededSnapshotMatchesLegacy pins the equivalence the fast path relies on:
// seeding the temporary index from the checkout's own index (stat cache reused)
// must produce exactly the tree the old read-tree path produced, across the
// states a working tree gets into.
func TestSeededSnapshotMatchesLegacy(t *testing.T) {
	// stagedOnly rebuilds the state in a fresh repository and returns its path.
	setup := map[string]func(t *testing.T, dir string){
		"clean": func(t *testing.T, dir string) {},
		"modified": func(t *testing.T, dir string) {
			writeFile(t, dir, "a.txt", "changed\n")
		},
		"untracked": func(t *testing.T, dir string) {
			writeFile(t, dir, "new.txt", "new\n")
		},
		"staged then modified again": func(t *testing.T, dir string) {
			writeFile(t, dir, "a.txt", "staged\n")
			gitT(t, dir, "add", "a.txt")
			writeFile(t, dir, "a.txt", "worktree\n")
		},
		"staged add removed from worktree": func(t *testing.T, dir string) {
			writeFile(t, dir, "gone.txt", "x\n")
			gitT(t, dir, "add", "gone.txt")
			if err := os.Remove(filepath.Join(dir, "gone.txt")); err != nil {
				t.Fatal(err)
			}
		},
		"cached removal with the file still there": func(t *testing.T, dir string) {
			gitT(t, dir, "rm", "-q", "--cached", "b.txt")
		},
		"staged deletion and a new file": func(t *testing.T, dir string) {
			gitT(t, dir, "rm", "-q", "b.txt")
			writeFile(t, dir, "c.txt", "c\n")
			gitT(t, dir, "add", "c.txt")
		},
	}
	for name, mutate := range setup {
		t.Run(name, func(t *testing.T) {
			dir := initRepo(t)
			writeFile(t, dir, "a.txt", "a\n")
			writeFile(t, dir, "b.txt", "b\n")
			gitT(t, dir, "add", "-A")
			gitT(t, dir, "commit", "-q", "-m", "base")
			mutate(t, dir)

			snap, err := TakeSnapshot(dir, SnapshotOptions{})
			if err != nil {
				t.Fatalf("snapshot: %v", err)
			}
			if snap.IndexFrom != "checkout" {
				t.Fatalf("index_from = %q, want the seeded path", snap.IndexFrom)
			}
			// The old path: an empty index, read-tree HEAD, add -A, write-tree.
			legacy := legacyTree(t, dir)
			if snap.Tree != legacy {
				t.Fatalf("seeded tree %s != legacy tree %s\nseeded files:\n%s\nlegacy files:\n%s",
					snap.Tree, legacy,
					gitT(t, dir, "ls-tree", "-r", "--name-only", snap.Tree),
					gitT(t, dir, "ls-tree", "-r", "--name-only", legacy))
			}
		})
	}
}

// legacyTree is the snapshot tree the old, unseeded staging produces.
func legacyTree(t *testing.T, dir string) string {
	t.Helper()
	idx := filepath.Join(t.TempDir(), "index")
	if err := os.WriteFile(idx, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	out := runWithIndex(t, dir, idx, "read-tree", "HEAD")
	_ = out
	runWithIndex(t, dir, idx, "add", "-A")
	return strings.TrimSpace(runWithIndex(t, dir, idx, "write-tree"))
}

// runWithIndex runs git with GIT_INDEX_FILE set.
func runWithIndex(t *testing.T, dir, idx string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_INDEX_FILE="+idx)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

// TestSeededSnapshotFallsBackOnIndexFlags: assume-unchanged and skip-worktree
// entries make a copied index hide a worktree change, so the snapshot must take
// the old path — and still see the change.
func TestSeededSnapshotFallsBackOnIndexFlags(t *testing.T) {
	cases := map[string]string{
		"assume-unchanged": "--assume-unchanged",
		"skip-worktree":    "--skip-worktree",
	}
	for name, flag := range cases {
		t.Run(name, func(t *testing.T) {
			dir := initRepo(t)
			writeFile(t, dir, "a.txt", "a\n")
			gitT(t, dir, "add", "-A")
			gitT(t, dir, "commit", "-q", "-m", "base")
			gitT(t, dir, "update-index", flag, "a.txt")
			writeFile(t, dir, "a.txt", "changed while flagged\n")

			snap, err := TakeSnapshot(dir, SnapshotOptions{})
			if err != nil {
				t.Fatal(err)
			}
			if snap.IndexFrom != "read-tree" {
				t.Fatalf("index_from = %q, want the fallback path", snap.IndexFrom)
			}
			if got := strings.TrimSpace(gitT(t, dir, "show", snap.Tree+":a.txt")); got != "changed while flagged" {
				t.Fatalf("the change was missed: %q", got)
			}
		})
	}
}

// TestSnapshotWithoutIndexFallsBack: a checkout whose index is gone (or was never
// written) still snapshots, through the old path.
func TestSnapshotWithoutIndexFallsBack(t *testing.T) {
	dir := initRepo(t)
	writeFile(t, dir, "a.txt", "a\n")
	gitT(t, dir, "add", "-A")
	gitT(t, dir, "commit", "-q", "-m", "base")
	writeFile(t, dir, "a.txt", "changed\n")
	// Move the index away for the duration of the snapshot.
	real := filepath.Join(dir, ".git", "index")
	saved := real + ".saved"
	if err := os.Rename(real, saved); err != nil {
		t.Skipf("no index to move: %v", err)
	}
	t.Cleanup(func() { _ = os.Rename(saved, real) })

	snap, err := TakeSnapshot(dir, SnapshotOptions{})
	if err != nil {
		t.Fatalf("snapshot without an index: %v", err)
	}
	if snap.IndexFrom != "read-tree" {
		t.Fatalf("index_from = %q, want the fallback", snap.IndexFrom)
	}
	if got := strings.TrimSpace(gitT(t, dir, "show", snap.Tree+":a.txt")); got != "changed" {
		t.Fatalf("snapshot content = %q", got)
	}
}

// TestSeededSnapshotKeepsExclusions: reuse of the stat cache must not change what
// the exclusion set removes.
func TestSeededSnapshotKeepsExclusions(t *testing.T) {
	dir := initRepo(t)
	writeIgnore(t, dir, "dist/\n")
	writeFile(t, dir, "a.txt", "a\n")
	writeFile(t, dir, "dist/out.js", "out\n")
	gitT(t, dir, "add", "-A")
	gitT(t, dir, "commit", "-q", "-m", "base")

	snap, err := TakeSnapshot(dir, SnapshotOptions{Excludes: []string{"dist/"}})
	if err != nil {
		t.Fatal(err)
	}
	if snap.IndexFrom != "checkout" {
		t.Fatalf("index_from = %q", snap.IndexFrom)
	}
	files := gitT(t, dir, "ls-tree", "-r", "--name-only", snap.Tree)
	if strings.Contains(files, "dist/out.js") {
		t.Fatalf("excluded file leaked:\n%s", files)
	}
}

// TestSeededSnapshotSeesARacyChange: a file rewritten in the same second, with
// the same size, is the classic case where a stat cache lies. The copy keeps the
// original index's timestamp so git's racy check still fires and the change is
// seen — exactly what `git status` does on the real index.
func TestSeededSnapshotSeesARacyChange(t *testing.T) {
	dir := initRepo(t)
	writeFile(t, dir, "f.txt", "one\n")
	gitT(t, dir, "add", "-A")
	gitT(t, dir, "commit", "-q", "-m", "base")
	// Settle the index, then touch the file so its mtime and the index's mtime
	// fall in the same second with the same size.
	gitT(t, dir, "update-index", "--refresh")
	idxPath := filepath.Join(dir, ".git", "index")
	info, err := os.Stat(idxPath)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, "f.txt", "two\n")
	if err := os.Chtimes(filepath.Join(dir, "f.txt"), info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}

	snap, err := TakeSnapshot(dir, SnapshotOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(gitT(t, dir, "show", snap.Tree+":f.txt")); got != "two" {
		t.Fatalf("a same-second same-size change was missed: %q (index_from=%s)", got, snap.IndexFrom)
	}
}

// countingFetcher records how often the history had to come over the wire.
type countingFetcher struct {
	inner Fetcher
	calls int
}

func (c *countingFetcher) Fetch(ctx context.Context, remotePath, sha, dstDir string) error {
	c.calls++
	return c.inner.Fetch(ctx, remotePath, sha, dstDir)
}

// TestHistoryComesFromTheLocalRepoWhenItCan: when the remote head is an ancestor
// of the local head, the answer is in this machine's own history — fetching it
// back over the wire would download the repository's whole history.
func TestHistoryComesFromTheLocalRepoWhenItCan(t *testing.T) {
	local, remote := pair(t)
	writeFile(t, local, "mod.txt", "ahead\n")
	gitT(t, local, "add", "-A")
	gitT(t, local, "commit", "-q", "-m", "ahead")

	fetcher := &countingFetcher{inner: localFetcher{dir: remote}}
	opts := syncOpts(local, remote, &dirUploader{dir: remote})
	opts.Fetcher = fetcher
	res, err := Sync(context.Background(), opts)
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if res.State != StateAhead {
		t.Fatalf("state = %v, want ahead", res.State)
	}
	if fetcher.calls != 0 {
		t.Fatalf("the remote was fetched %d time(s) although the local history had the answer", fetcher.calls)
	}
}

// TestHistoryIsFetchedWhenTheRemoteIsAhead: the remote's commits are not known
// here, so they do have to travel.
func TestHistoryIsFetchedWhenTheRemoteIsAhead(t *testing.T) {
	local, remote := pair(t)
	writeFile(t, remote, "mod.txt", "remote ahead\n")
	gitT(t, remote, "add", "-A")
	gitT(t, remote, "commit", "-q", "-m", "remote ahead")

	fetcher := &countingFetcher{inner: localFetcher{dir: remote}}
	opts := syncOpts(local, remote, &dirUploader{dir: remote})
	opts.Fetcher = fetcher
	res, err := Sync(context.Background(), opts)
	if err == nil {
		t.Fatalf("expected a refusal, got %+v", res)
	}
	if fetcher.calls == 0 {
		t.Fatal("the remote history was never fetched")
	}
}

// TestHistoryKnownLocallyNeedsNoFetch: when this machine already holds the
// remote head (a branch moved aside, a previous sync), the ancestry question is
// answered without downloading the repository again.
func TestHistoryKnownLocallyNeedsNoFetch(t *testing.T) {
	local, remote := pair(t)
	// A commit the remote is on, which this checkout also has (it is where the
	// clone came from) but is no longer its HEAD.
	writeFile(t, local, "mod.txt", "remote side\n")
	gitT(t, local, "add", "-A")
	gitT(t, local, "commit", "-q", "-m", "remote ahead")
	remoteHead := strings.TrimSpace(gitT(t, local, "rev-parse", "HEAD"))
	gitT(t, remote, "fetch", "-q", local, remoteHead)
	gitT(t, remote, "reset", "-q", "--hard", remoteHead)
	// Move the local branch back: the remote head is now an ancestor of a commit
	// this repo knows, so "behind" is a local question.
	gitT(t, local, "reset", "-q", "--hard", "HEAD~1")

	fetcher := &countingFetcher{inner: localFetcher{dir: remote}}
	opts := syncOpts(local, remote, &dirUploader{dir: remote})
	opts.Fetcher = fetcher
	res, err := Sync(context.Background(), opts)
	if err == nil {
		t.Fatalf("expected the behind refusal, got %+v", res)
	}
	if _, ok := err.(*ConflictError); !ok {
		t.Fatalf("error = %T %v", err, err)
	}
	if fetcher.calls != 0 {
		t.Fatalf("the remote history was fetched %d time(s) although this repo knows it", fetcher.calls)
	}
}

// TestHistoryDivergedStillFetches: a branch this machine has never seen has to
// come over the wire before it can be compared — and before force sends anything.
func TestHistoryDivergedStillFetches(t *testing.T) {
	local, remote := pair(t)
	writeFile(t, local, "mod.txt", "local side\n")
	gitT(t, local, "add", "-A")
	gitT(t, local, "commit", "-q", "-m", "local ahead")
	writeFile(t, remote, "mod.txt", "remote side\n")
	gitT(t, remote, "add", "-A")
	gitT(t, remote, "commit", "-q", "-m", "remote ahead")

	fetcher := &countingFetcher{inner: localFetcher{dir: remote}}
	opts := syncOpts(local, remote, &dirUploader{dir: remote})
	opts.Fetcher = fetcher
	_, err := Sync(context.Background(), opts)
	if err == nil {
		t.Fatal("expected a diverged refusal")
	}
	if _, ok := err.(*ConflictError); !ok {
		t.Fatalf("error = %T %v", err, err)
	}
	if fetcher.calls == 0 {
		t.Fatal("a branch this machine has never seen must be fetched")
	}
}

// TestNoopNeverFetchesTheRemote: an identical checkout must not touch the network
// for history at all — a stray fetch here downloads a large repository to answer
// nothing.
func TestNoopNeverFetchesTheRemote(t *testing.T) {
	local, remote := pair(t)
	fetcher := &countingFetcher{inner: localFetcher{dir: remote}}
	opts := syncOpts(local, remote, &dirUploader{dir: remote})
	opts.Fetcher = fetcher
	res, err := Sync(context.Background(), opts)
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if !res.Noop {
		t.Fatalf("action = %q, want noop", res.Action)
	}
	if fetcher.calls != 0 {
		t.Fatalf("a noop fetched the remote %d time(s)", fetcher.calls)
	}
}

// TestFilesOnlySyncSeedsFromTheLocalRepo: same head, dirty files — the payload's
// prerequisite comes with the snapshot ref, so still no separate remote fetch.
func TestFilesOnlySyncSeedsFromTheLocalRepo(t *testing.T) {
	local, remote := pair(t)
	writeFile(t, local, "mod.txt", "changed\n")
	fetcher := &countingFetcher{inner: localFetcher{dir: remote}}
	opts := syncOpts(local, remote, &dirUploader{dir: remote})
	opts.Fetcher = fetcher
	res, err := Sync(context.Background(), opts)
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if res.Action != "files" {
		t.Fatalf("action = %q, want files", res.Action)
	}
	if fetcher.calls != 0 {
		t.Fatalf("a files-only sync fetched the remote history %d time(s)", fetcher.calls)
	}
}
