package gitp2p

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// reposServer starts the bridge handler over a temporary cache root.
func reposServer(t *testing.T) (*httptest.Server, string) {
	t.Helper()
	root := t.TempDir()
	handler := NewHTTPHandler(HTTPOptions{
		Repos:     []string{root},
		CacheRoot: root,
		Warnf:     func(string, ...any) {},
	})
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return server, root
}

// TestReposListEndpoint: the JSON endpoint answers with the registry document.
func TestReposListEndpoint(t *testing.T) {
	server, root := reposServer(t)
	cache := filepath.Join(root, "ai")
	if err := os.MkdirAll(cache, 0o755); err != nil {
		t.Fatal(err)
	}
	recordCache(root, loadIndex(root), "github.com/xhd2015/ai-critic", "https://github.com/xhd2015/ai-critic.git", cache, true, CacheRequest{User: "modern-go"})

	resp, err := http.Post(server.URL+"/_repos/list", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	var doc ReposDocument
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		t.Fatal(err)
	}
	if doc.Kind != "repos.list" || doc.Schema != 1 || doc.CacheRoot != root {
		t.Fatalf("document header = %+v", doc)
	}
	if len(doc.Repos) != 1 || doc.Repos[0].Name != "ai" || doc.Repos[0].CreatedBy != "modern-go" {
		t.Fatalf("repos = %+v", doc.Repos)
	}
}

// TestReposListStreamFrames: the streamed form carries the tree lines and closes
// with the same document.
func TestReposListStreamFrames(t *testing.T) {
	server, root := reposServer(t)
	for _, name := range []string{"ai", "dot-pkgs"} {
		dir := filepath.Join(root, name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		recordCache(root, loadIndex(root), "github.com/xhd2015/"+name, "https://github.com/xhd2015/"+name, dir, true, CacheRequest{})
	}

	resp, err := http.Post(server.URL+"/_repos/list/stream", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body := readAll(t, resp)
	if !strings.Contains(body, `"verbatim":true`) {
		t.Fatalf("lines are not marked verbatim:\n%s", body)
	}
	for _, want := range []string{"├── ", "└── ", `"type":"done"`, `"kind":"repos.list"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("stream is missing %q:\n%s", want, body)
		}
	}
}

// TestReposWorktreesStreamLive: the worktrees come from git, so a worktree
// created after the registry entry still shows up.
func TestReposWorktreesStreamLive(t *testing.T) {
	server, root := reposServer(t)
	cache := filepath.Join(root, "app")
	gitT(t, root, "init", "-q", cache)
	gitT(t, cache, "config", "user.email", "t@example.com")
	gitT(t, cache, "config", "user.name", "t")
	writeFile(t, cache, "a.txt", "a\n")
	gitT(t, cache, "add", "-A")
	gitT(t, cache, "commit", "-q", "-m", "base")
	gitT(t, cache, "worktree", "add", "-q", "-b", "feature", filepath.Join(root, "app-feature"))
	recordCache(root, loadIndex(root), "github.com/x/app", "git@github.com:x/app.git", cache, true, CacheRequest{User: "codelens-dev"})

	resp, err := http.Post(server.URL+"/_repos/worktrees", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var doc ReposWorktreesDocument
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		t.Fatal(err)
	}
	if doc.Kind != "repos.worktrees" || len(doc.Repos) != 1 {
		t.Fatalf("document = %+v", doc)
	}
	worktrees := doc.Repos[0].Worktrees
	if len(worktrees) != 2 {
		t.Fatalf("worktrees = %+v", worktrees)
	}
	if !worktrees[0].Cache {
		t.Fatalf("the cache is not marked: %+v", worktrees[0])
	}
	if doc.Repos[0].CreatedBy != "codelens-dev" {
		t.Fatalf("the registry fields are missing from the merged view: %+v", doc.Repos[0].Repo)
	}
}

// TestReposEndpointsRejectGET: both are POST-only, like the other helpers.
func TestReposEndpointsRejectGET(t *testing.T) {
	server, _ := reposServer(t)
	resp, err := http.Get(server.URL + "/_repos/list")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405", resp.StatusCode)
	}
}

// TestReposListMissingRoot: a cache root that does not exist is an error, not an
// empty listing that looks like a fresh machine.
func TestReposListMissingRoot(t *testing.T) {
	if _, err := BuildReposDocument(filepath.Join(t.TempDir(), "nope")); err == nil {
		t.Fatal("a missing cache root must fail")
	}
}

// readAll drains a response body.
func readAll(t *testing.T, resp *http.Response) string {
	t.Helper()
	var b strings.Builder
	buf := make([]byte, 4096)
	for {
		n, err := resp.Body.Read(buf)
		b.Write(buf[:n])
		if err != nil {
			break
		}
	}
	return b.String()
}
