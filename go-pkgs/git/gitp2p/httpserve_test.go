package gitp2p

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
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
