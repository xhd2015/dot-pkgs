package gitp2p

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func newHandler(t *testing.T, roots ...string) *httptest.Server {
	t.Helper()
	h := NewHTTPHandler(HTTPOptions{Repos: roots, Warnf: func(format string, args ...any) {
		t.Logf("handler: "+format, args...)
	}})
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv
}

// TestFetchOverHTTP is the end-to-end wire test: a real git client fetches a
// repository through the handler, with no server-side config involved.
func TestFetchOverHTTP(t *testing.T) {
	dir := initRepo(t)
	head := gitT(t, dir, "rev-parse", "HEAD")
	root := filepath.Dir(dir)

	srv := newHandler(t, root)
	url := srv.URL + "/" + EncodeRepo(dir)

	out, err := exec.Command("git", "ls-remote", url).CombinedOutput()
	if err != nil {
		t.Fatalf("ls-remote: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), head) {
		t.Fatalf("ls-remote did not advertise %s:\n%s", head, out)
	}

	scratch := t.TempDir()
	gitT(t, scratch, "init", "-q", ".")
	cmd := exec.Command("git", "-C", scratch, "fetch", "-q", url, head)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("fetch by sha: %v\n%s", err, out)
	}
	if got := gitT(t, scratch, "cat-file", "-t", head); got != "commit" {
		t.Fatalf("fetched object type = %q", got)
	}
}

func TestHandlerRejectsOutsideRoots(t *testing.T) {
	dir := initRepo(t)
	srv := newHandler(t, filepath.Dir(dir)) // root is the parent

	resp, err := http.Get(srv.URL + "/" + EncodeRepo("/etc") + "/info/refs?service=git-upload-pack")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status = %d want 403", resp.StatusCode)
	}

	// Traversal out of the root must be refused as well.
	trav := filepath.Dir(dir) + "/../etc"
	resp2, err := http.Get(srv.URL + "/" + EncodeRepo(trav) + "/info/refs?service=git-upload-pack")
	if err != nil {
		t.Fatal(err)
	}
	defer resp2.Body.Close()
	if resp2.StatusCode != http.StatusForbidden {
		t.Fatalf("traversal status = %d want 403", resp2.StatusCode)
	}
}

func TestHandlerRejectsNonRepoAndBadService(t *testing.T) {
	dir := initRepo(t)
	srv := newHandler(t, filepath.Dir(dir))

	empty := filepath.Join(filepath.Dir(dir), "empty")
	os.MkdirAll(empty, 0o755)
	resp, err := http.Get(srv.URL + "/" + EncodeRepo(empty) + "/info/refs?service=git-upload-pack")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("non-repo status = %d want 404", resp.StatusCode)
	}

	resp2, err := http.Get(srv.URL + "/" + EncodeRepo(dir) + "/info/refs?service=git-receive-pack")
	if err != nil {
		t.Fatal(err)
	}
	defer resp2.Body.Close()
	if resp2.StatusCode != http.StatusBadRequest {
		t.Fatalf("bad service status = %d want 400", resp2.StatusCode)
	}

	resp3, err := http.Get(srv.URL + "/" + EncodeRepo("relative/path") + "/info/refs?service=git-upload-pack")
	if err != nil {
		t.Fatal(err)
	}
	defer resp3.Body.Close()
	if resp3.StatusCode != http.StatusBadRequest {
		t.Fatalf("relative repo status = %d want 400", resp3.StatusCode)
	}
}

// TestFetchLinkedWorktree covers the ".git is a file" shape that the shared
// workspace uses: a linked worktree must be servable like a plain checkout.
func TestFetchLinkedWorktree(t *testing.T) {
	dir := initRepo(t)
	commit(t, dir, "second")
	head := gitT(t, dir, "rev-parse", "HEAD")

	wt := filepath.Join(t.TempDir(), "wt")
	gitT(t, dir, "worktree", "add", "--detach", wt, head)
	if fi, err := os.Stat(filepath.Join(wt, ".git")); err != nil || fi.IsDir() {
		t.Fatalf("expected .git to be a file in a linked worktree")
	}

	srv := newHandler(t, filepath.Dir(wt))
	out, err := exec.Command("git", "ls-remote", srv.URL+"/"+EncodeRepo(wt)).CombinedOutput()
	if err != nil {
		t.Fatalf("ls-remote linked worktree: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), head) {
		t.Fatalf("linked worktree advertisement missing %s:\n%s", head, out)
	}
}

// syncRequest builds the bundle a client would upload, so the /sync route can be
// exercised without the CLI.
func syncRequest(t *testing.T, source, remote string) (body []byte, target, snapshot string) {
	t.Helper()
	target = strings.TrimSpace(gitT(t, source, "rev-parse", "HEAD"))
	snap, err := TakeSnapshot(source, SnapshotOptions{})
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	snapshot = strings.TrimSpace(gitT(t, source, "commit-tree", snap.Tree, "-p", target, "-m", "gitp2p snapshot"))
	gitT(t, source, "update-ref", "refs/gitp2p/snap", snapshot)
	t.Cleanup(func() { _, _ = gitOutput(source, "update-ref", "-d", "refs/gitp2p/snap") })

	dir := t.TempDir()
	bundlePath := filepath.Join(dir, "sync.bundle")
	gitT(t, source, "bundle", "create", bundlePath, "refs/gitp2p/snap", "--not", target)
	body, err = os.ReadFile(bundlePath)
	if err != nil {
		t.Fatalf("read bundle: %v", err)
	}
	return body, target, snapshot
}

// postSync sends the multipart request a real client sends: a meta part with the
// landing instructions, and the bundle itself.
func postSync(t *testing.T, srvURL, repo string, body []byte, req SyncRequest) (*http.Response, string) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	metaPart, err := mw.CreateFormField("meta")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.NewEncoder(metaPart).Encode(req); err != nil {
		t.Fatal(err)
	}
	bundlePart, err := mw.CreateFormFile("bundle", "sync.bundle")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bundlePart.Write(body); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}

	u := srvURL + "/" + EncodeRepo(repo) + "/sync"
	resp, err := http.Post(u, mw.FormDataContentType(), &buf)
	if err != nil {
		t.Fatalf("post sync: %v", err)
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	return resp, string(out)
}

// TestSyncRouteAppliesBundle is the end-to-end wire test for POST /sync.
func TestSyncRouteAppliesBundle(t *testing.T) {
	local := initRepo(t)
	writeFile(t, local, "mod.txt", "base\n")
	gitT(t, local, "add", "-A")
	gitT(t, local, "commit", "-q", "-m", "files")

	remote := filepath.Join(t.TempDir(), "remote")
	gitT(t, local, "clone", "-q", local, remote)
	gitT(t, remote, "config", "user.email", "t@example.com")
	gitT(t, remote, "config", "user.name", "t")
	gitT(t, remote, "config", "core.hooksPath", t.TempDir())

	// The change to ship: one modified file and one new file.
	writeFile(t, local, "mod.txt", "changed\n")
	writeFile(t, local, "added.txt", "new\n")

	body, target, snapshot := syncRequest(t, local, remote)
	srv := newHandler(t, t.TempDir(), filepath.Dir(remote))
	req := SyncRequest{Repo: remote, Target: target, Snapshot: snapshot, Ignored: DefaultExcludes()}
	resp, out := postSync(t, srv.URL, remote, body, req)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d body = %s", resp.StatusCode, out)
	}
	if got, want := statusPorcelain(t, remote), statusPorcelain(t, local); got != want {
		t.Fatalf("remote status:\n%s\nwant:\n%s", got, want)
	}
	if got, want := probeDir(t, remote, FactsRequest{}).Tree, probeDir(t, local, FactsRequest{}).Tree; got != want {
		t.Fatalf("tree mismatch after sync: %s vs %s", got, want)
	}

	// A hand edit on the remote must be refused with 409.
	writeFile(t, remote, "mod.txt", "hand edited\n")
	writeFile(t, local, "mod.txt", "changed again\n")
	body, target, snapshot = syncRequest(t, local, remote)
	req = SyncRequest{Repo: remote, Target: target, Snapshot: snapshot, Ignored: DefaultExcludes()}
	resp2, out2 := postSync(t, srv.URL, remote, body, req)
	if resp2.StatusCode != http.StatusConflict {
		t.Fatalf("status = %d body = %s, want 409", resp2.StatusCode, out2)
	}
	content, readErr := os.ReadFile(filepath.Join(remote, "mod.txt"))
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(content) != "hand edited\n" {
		t.Fatalf("remote was overwritten despite the conflict: %q", content)
	}
}

// TestSyncRouteRejectsGet keeps the endpoint write-only.
func TestSyncRouteRejectsGet(t *testing.T) {
	dir := initRepo(t)
	srv := newHandler(t, filepath.Dir(dir))
	resp, err := http.Get(srv.URL + "/" + EncodeRepo(dir) + "/sync")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d want 405", resp.StatusCode)
	}
}

// TestTildeExpandsBeforeValidation locks the order that used to be wrong: "~/x"
// is not an absolute path, so expansion has to happen before the path is
// validated, otherwise --user never works.
func TestTildeExpandsBeforeValidation(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home directory")
	}
	srv := newHandler(t, home)

	// A home-relative path that is not a repository: the answer has to be "not a
	// git repository", not "repository must be an absolute path".
	missing := "~/gitp2p-does-not-exist-" + filepath.Base(t.TempDir())

	body, err := json.Marshal(FactsRequest{Mode: IgnoreUnion})
	if err != nil {
		t.Fatal(err)
	}
	resp, err := httpPostJSON(srv.URL+"/"+EncodeRepo(missing)+"/facts", body)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	msg, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("facts status = %d body = %s, want 404 (path was expanded, then rejected)", resp.StatusCode, msg)
	}
	if strings.Contains(string(msg), "absolute path") {
		t.Fatalf("path was validated before expansion: %s", msg)
	}

	// The same for /sync: the meta part carries the user whose home to expand.
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	metaPart, err := mw.CreateFormField("meta")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.NewEncoder(metaPart).Encode(SyncRequest{
		Repo: missing, Target: strings.Repeat("a", 40), Snapshot: strings.Repeat("b", 40),
	}); err != nil {
		t.Fatal(err)
	}
	bundlePart, err := mw.CreateFormFile("bundle", "b.bundle")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bundlePart.Write([]byte("x")); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	resp2, err := http.Post(srv.URL+"/"+EncodeRepo(missing)+"/sync", mw.FormDataContentType(), &buf)
	if err != nil {
		t.Fatal(err)
	}
	defer resp2.Body.Close()
	msg2, _ := io.ReadAll(resp2.Body)
	if resp2.StatusCode == http.StatusBadRequest && strings.Contains(string(msg2), "absolute path") {
		t.Fatalf("/sync validated the path before expansion: %s", msg2)
	}
}

func TestExpandUser(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home directory")
	}
	got, err := ExpandUser("~/src/x", "")
	if err != nil {
		t.Fatal(err)
	}
	if got != filepath.Join(home, "src/x") {
		t.Fatalf("ExpandUser = %q, want under %q", got, home)
	}
	if passthrough, err := ExpandUser("/abs/path", ""); err != nil || passthrough != "/abs/path" {
		t.Fatalf("absolute path changed: %q %v", passthrough, err)
	}
	if _, err := ExpandUser("~other/x", ""); err == nil {
		t.Fatal("expected an error for a home-relative path with a user prefix")
	}
}

// TestSyncLockSerialisesPerCheckout covers the concurrency guard: a second sync
// on the same checkout is refused instead of interleaving with the first.
func TestSyncLockSerialisesPerCheckout(t *testing.T) {
	dir := t.TempDir()
	unlock, ok := lockCheckout(dir)
	if !ok {
		t.Fatal("first lock was refused")
	}
	if _, second := lockCheckout(dir); second {
		t.Fatal("second lock on the same checkout was granted")
	}
	unlock()
	if release, third := lockCheckout(dir); !third {
		t.Fatal("lock was not released")
	} else {
		release()
	}
	// A different checkout is independent.
	other := t.TempDir()
	unlockA, okA := lockCheckout(dir)
	unlockB, okB := lockCheckout(other)
	if !okA || !okB {
		t.Fatal("locks on different checkouts must not block each other")
	}
	unlockA()
	unlockB()
}

// TestSyncTimeoutFails makes sure a hung git command surfaces as an error rather
// than blocking the request forever.
func TestSyncTimeoutFails(t *testing.T) {
	if _, err := gitOutputTimeout(t.TempDir(), time.Millisecond, "gc", "--quiet"); err == nil {
		t.Fatal("expected a timeout error")
	}
}
