package gitp2p

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// postSyncPath sends the multipart sync request to one URL (sync or
// sync/stream) and returns status, content type and the raw body.
func postSyncPath(t *testing.T, url string, body []byte, req SyncRequest) (int, string, string) {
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
	resp, err := http.Post(url, mw.FormDataContentType(), &buf)
	if err != nil {
		t.Fatalf("post sync stream: %v", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header.Get("Content-Type"), string(raw)
}

// parseStreamFrames splits an SSE response body into its JSON frames.
func parseStreamFrames(t *testing.T, body string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, chunk := range strings.Split(body, "\n\n") {
		chunk = strings.TrimSpace(chunk)
		if chunk == "" {
			continue
		}
		if !strings.HasPrefix(chunk, "data: ") {
			t.Fatalf("unexpected frame: %q", chunk)
		}
		var frame map[string]any
		if err := json.Unmarshal([]byte(strings.TrimPrefix(chunk, "data: ")), &frame); err != nil {
			t.Fatalf("frame is not JSON: %v (%q)", err, chunk)
		}
		out = append(out, frame)
	}
	return out
}

// postSyncStream posts the multipart body to /sync/stream and returns the
// status, Content-Type and raw SSE body.
func postSyncStream(t *testing.T, srvURL, repo string, body []byte, req SyncRequest) (int, string, string) {
	t.Helper()
	status, contentType, out := postSyncPath(t, srvURL+"/"+EncodeRepo(repo)+"/sync/stream", body, req)
	return status, contentType, out
}

// TestSyncStreamEmitsStepsThenDone: the streaming sync answers with SSE frames:
// the steps of the apply arrive as steps, and the last frame carries the same
// document the JSON endpoint returns.
func TestSyncStreamEmitsStepsThenDone(t *testing.T) {
	local := initRepo(t)
	writeFile(t, local, "mod.txt", "base\n")
	gitT(t, local, "add", "-A")
	gitT(t, local, "commit", "-q", "-m", "files")

	remote := filepath.Join(t.TempDir(), "remote")
	gitT(t, local, "clone", "-q", local, remote)
	gitT(t, remote, "config", "user.email", "t@example.com")
	gitT(t, remote, "config", "user.name", "t")
	gitT(t, remote, "config", "core.hooksPath", t.TempDir())

	writeFile(t, local, "mod.txt", "changed\n")
	writeFile(t, local, "added.txt", "new\n")

	body, target, snapshot := syncRequest(t, local, remote)
	srv := newHandler(t, t.TempDir(), filepath.Dir(remote))
	req := SyncRequest{Repo: remote, Target: target, Snapshot: snapshot, Ignored: DefaultExcludes()}
	status, ct, out := postSyncStream(t, srv.URL, remote, body, req)
	if status != http.StatusOK {
		t.Fatalf("status = %d body = %s", status, out)
	}
	if !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("content type = %q, want text/event-stream", ct)
	}

	frames := parseStreamFrames(t, out)
	if len(frames) == 0 {
		t.Fatal("no frames")
	}
	last := frames[len(frames)-1]
	if got := last["type"]; got != "done" {
		t.Fatalf("last frame type = %v, want done (%v)", got, frames)
	}
	response, ok := last["response"].(map[string]any)
	if !ok {
		t.Fatalf("done frame has no response: %v", last)
	}
	if got := response["head_after"]; got != target {
		t.Fatalf("head_after = %v, want %s", got, target)
	}
	// One step before the done: the applied summary.
	if len(frames) < 2 || frames[0]["type"] != "step" || frames[0]["step"] != "applied" {
		t.Fatalf("frames = %v, want an applied step first", frames)
	}
	// The checkout really moved.
	if got, want := statusPorcelain(t, remote), statusPorcelain(t, local); got != want {
		t.Fatalf("remote status:\n%s\nwant:\n%s", got, want)
	}
}

// TestSyncStreamForcedReportsDiscardAndBackup: a forced apply streams the
// discard list and the backup as they are made, then the applied step.
func TestSyncStreamForcedReportsDiscardAndBackup(t *testing.T) {
	local := initRepo(t)
	writeFile(t, local, "mod.txt", "base\n")
	gitT(t, local, "add", "-A")
	gitT(t, local, "commit", "-q", "-m", "files")

	remote := filepath.Join(t.TempDir(), "remote")
	gitT(t, local, "clone", "-q", local, remote)
	gitT(t, remote, "config", "user.email", "t@example.com")
	gitT(t, remote, "config", "user.name", "t")
	gitT(t, remote, "config", "core.hooksPath", t.TempDir())

	writeFile(t, remote, "mod.txt", "edited on the pod\n")
	writeFile(t, local, "mod.txt", "local version\n")

	body, target, snapshot := syncRequest(t, local, remote)
	srv := newHandler(t, t.TempDir(), filepath.Dir(remote))
	req := SyncRequest{Repo: remote, Target: target, Snapshot: snapshot, Ignored: DefaultExcludes(), Force: true}
	status, _, out := postSyncStream(t, srv.URL, remote, body, req)
	if status != http.StatusOK {
		t.Fatalf("status = %d body = %s", status, out)
	}
	frames := parseStreamFrames(t, out)
	steps := map[string]map[string]any{}
	for _, f := range frames {
		if f["type"] == "step" {
			steps[f["step"].(string)] = f
		}
	}
	for _, want := range []string{"discard", "backup", "applied"} {
		if _, ok := steps[want]; !ok {
			t.Fatalf("missing step %q in %v", want, frames)
		}
	}
	// The discard frame names the path the force replaced.
	paths, _ := steps["discard"]["paths"].([]any)
	if len(paths) == 0 {
		t.Fatalf("discard step does not name the replaced path: %v", steps["discard"])
	}
	// The backup frame carries the recovery lines the CLI prints.
	recovery, _ := steps["backup"]["recovery"].([]any)
	if len(recovery) == 0 {
		t.Fatalf("backup step has no recovery lines: %v", steps["backup"])
	}
}

// TestSyncStreamReportsConflictAsAnErrorFrame: a refusal mid-stream arrives as
// an error frame flagged conflict, not as a truncated stream.
func TestSyncStreamReportsConflictAsAnErrorFrame(t *testing.T) {
	local := initRepo(t)
	writeFile(t, local, "mod.txt", "base\n")
	gitT(t, local, "add", "-A")
	gitT(t, local, "commit", "-q", "-m", "files")

	remote := filepath.Join(t.TempDir(), "remote")
	gitT(t, local, "clone", "-q", local, remote)
	gitT(t, remote, "config", "user.email", "t@example.com")
	gitT(t, remote, "config", "user.name", "t")
	gitT(t, remote, "config", "core.hooksPath", t.TempDir())

	writeFile(t, remote, "mod.txt", "edited on the pod\n")
	writeFile(t, local, "mod.txt", "local version\n")

	body, target, snapshot := syncRequest(t, local, remote)
	srv := newHandler(t, t.TempDir(), filepath.Dir(remote))
	req := SyncRequest{Repo: remote, Target: target, Snapshot: snapshot, Ignored: DefaultExcludes()}
	status, _, out := postSyncStream(t, srv.URL, remote, body, req)
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200 with an error frame (body = %s)", status, out)
	}
	frames := parseStreamFrames(t, out)
	if len(frames) == 0 || frames[0]["type"] != "error" {
		t.Fatalf("frames = %v, want an error frame", frames)
	}
	if conflict, _ := frames[0]["conflict"].(bool); !conflict {
		t.Fatalf("error frame is not flagged conflict: %v", frames[0])
	}
}

// TestInitStreamSendsTheWorktreeStep: the streaming init reports the worktree
// step, then the result document.
func TestInitStreamSendsTheWorktreeStep(t *testing.T) {
	home := t.TempDir()
	cacheRoot := filepath.Join(home, "repos")
	if err := os.MkdirAll(cacheRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	srv := newHandlerWithCache(t, home, cacheRoot)

	local := initRepo(t)
	writeFile(t, local, "a.txt", "a\n")
	gitT(t, local, "add", "-A")
	gitT(t, local, "commit", "-q", "-m", "a")
	gitT(t, local, "remote", "add", "origin", "git@github.com:xhd2015/demo.git")

	var info CacheInfo
	postJSONInto(t, srv.URL+"/api/gitp2p/_cache/lookup", CacheRequest{
		Origin: "ssh://git@github.com/xhd2015/demo", Basename: "demo", User: "root",
	}, &info)
	bundle := filepath.Join(t.TempDir(), "b.bundle")
	head := strings.TrimSpace(gitT(t, local, "rev-parse", "HEAD"))
	gitT(t, local, "update-ref", "refs/gitp2p/cache", head)
	gitT(t, local, "bundle", "create", bundle, "refs/gitp2p/cache")
	uploadBundle(t, srv.URL+"/api/gitp2p/_cache/fetch", map[string]string{"cache": info.Cache}, bundle)

	target := filepath.Join(home, "workspaces", "demo")
	body := mustJSON(InitRequest{Cache: info.Cache, Commit: head, Branch: "master", User: "root", Target: target})
	resp, err := http.Post(srv.URL+"/api/gitp2p/"+EncodeRepo(target)+"/init/stream", "application/json", strings.NewReader(string(body)))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("content type = %q", ct)
	}
	raw, _ := io.ReadAll(resp.Body)
	frames := parseStreamFrames(t, string(raw))
	if len(frames) < 2 || frames[0]["type"] != "step" || frames[0]["step"] != "worktree" {
		t.Fatalf("frames = %v", frames)
	}
	if got := frames[0]["path"]; got != target {
		t.Fatalf("worktree step path = %v, want %s", got, target)
	}
	if last := frames[len(frames)-1]; last["type"] != "done" {
		t.Fatalf("last frame = %v, want done", last)
	}
	if !isCheckout(target) {
		t.Fatal("the target is not a checkout")
	}
}
