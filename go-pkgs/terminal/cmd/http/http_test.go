package cmdhttp

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	cmd "github.com/xhd2015/dot-pkgs/go-pkgs/terminal/cmd"
	"github.com/xhd2015/dot-pkgs/go-pkgs/terminal/cmd/models"
	cmdtypes "github.com/xhd2015/dot-pkgs/go-pkgs/terminal/cmd/types"
)

func newHTTPTestEngine(t *testing.T, run cmd.RunFunc) (*cmd.Engine, string) {
	t.Helper()
	dataDir := t.TempDir()
	workspace := t.TempDir()
	if run == nil {
		run = func(_ context.Context, spec cmd.RunSpec) error {
			if spec.OnStart != nil {
				spec.OnStart(1)
			}
			_, err := io.WriteString(spec.Stdout, spec.Line+"\n")
			return err
		}
	}
	e := cmd.New(cmd.Options{
		DataDir:      func() (string, error) { return dataDir, nil },
		HistoryFiles: func() []string { return nil },
		Resolve: func(_ context.Context, target models.Target) (models.Scope, error) {
			if strings.TrimSpace(target.Dir) != "" {
				dir, err := cmd.ResolveDir(target.Dir)
				if err != nil {
					return models.Scope{}, err
				}
				return models.Scope{Key: cmd.DirKey(dir), FixedDir: dir, Target: target}, nil
			}
			if target.SessionID == 1 {
				return models.Scope{Key: cmd.SessionKey("dsh", "s1"), SessionKey: "dsh\x00s1", Target: target}, nil
			}
			return models.Scope{}, errors.New("sessionId is required")
		},
		Workspace: func(context.Context, models.Scope) (string, error) { return workspace, nil },
		Run:       run,
	})
	return e, workspace
}

func doJSON(t *testing.T, client *http.Client, method, u string, body string, out any) int {
	t.Helper()
	req, err := http.NewRequest(method, u, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if out != nil && resp.StatusCode == http.StatusOK {
		if err := json.Unmarshal(raw, out); err != nil {
			t.Fatalf("%s %s: %v: %s", method, u, err, raw)
		}
	}
	return resp.StatusCode
}

func TestHTTPRoutes(t *testing.T) {
	e, workspace := newHTTPTestEngine(t, nil)
	mux := http.NewServeMux()
	Register(mux, e, DefaultRoutes())
	srv := httptest.NewServer(mux)
	defer srv.Close()
	client := srv.Client()

	var meta models.RunMeta
	if code := doJSON(t, client, http.MethodPost, srv.URL+"/api/cmd/run",
		`{"sessionId":1,"command":"echo hi","tab":"cmd:1"}`, &meta); code != http.StatusOK {
		t.Fatalf("start=%d", code)
	}
	// Poll to completion.
	deadline := time.Now().Add(2 * time.Second)
	var chunk models.RunChunk
	for {
		if code := doJSON(t, client, http.MethodGet, srv.URL+"/api/cmd/run?sessionId=1&runId="+url.QueryEscape(meta.RunID)+"&cursor=0", "", &chunk); code != http.StatusOK {
			t.Fatalf("read=%d", code)
		}
		if chunk.Status != cmdtypes.RunStatusRunning {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("run did not finish")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if strings.TrimSpace(chunk.Chunk) != "echo hi" || chunk.Status != cmdtypes.RunStatusExited {
		t.Fatalf("chunk = %+v", chunk)
	}

	var catalog models.Catalog
	if code := doJSON(t, client, http.MethodGet, srv.URL+"/api/cmd/commands?sessionId=1&tab=cmd:1", "", &catalog); code != http.StatusOK || len(catalog.Recent) != 1 {
		t.Fatalf("commands=%d %+v", code, catalog)
	}
	var page models.SuggestPage
	if code := doJSON(t, client, http.MethodGet, srv.URL+"/api/cmd/suggest?sessionId=1&q=echo", "", &page); code != http.StatusOK || len(page.Items) == 0 {
		t.Fatalf("suggest=%d %+v", code, page)
	}
	var cwd models.CwdView
	if code := doJSON(t, client, http.MethodGet, srv.URL+"/api/cmd/cwd?sessionId=1", "", &cwd); code != http.StatusOK || cwd.Cwd != workspace {
		t.Fatalf("cwd=%d %+v", code, cwd)
	}
	sub := filepath.Join(workspace, "sub")
	if err := os.MkdirAll(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	if code := doJSON(t, client, http.MethodPut, srv.URL+"/api/cmd/cwd", `{"sessionId":1,"path":"sub"}`, &cwd); code != http.StatusOK || cwd.Cwd != sub {
		t.Fatalf("set cwd=%d %+v", code, cwd)
	}
	if code := doJSON(t, client, http.MethodPatch, srv.URL+"/api/cmd/cwd", `{}`, nil); code != http.StatusMethodNotAllowed {
		t.Fatalf("patch cwd=%d", code)
	}
	var cleared models.Catalog
	if code := doJSON(t, client, http.MethodDelete, srv.URL+"/api/cmd/runs?sessionId=1&tab=cmd:1", "", &cleared); code != http.StatusOK || len(cleared.Recent) != 0 {
		t.Fatalf("clear=%d %+v", code, cleared)
	}
}

func TestHTTPInputStopAndLegacyPrefix(t *testing.T) {
	inputCh := make(chan string, 1)
	run := func(ctx context.Context, spec cmd.RunSpec) error {
		if spec.OnStart != nil {
			spec.OnStart(9)
		}
		go func() {
			data, _ := io.ReadAll(spec.Stdin)
			inputCh <- string(data)
		}()
		<-ctx.Done()
		return nil
	}
	e, _ := newHTTPTestEngine(t, run)
	mux := http.NewServeMux()
	Register(mux, e, Routes{API: "/api/orchestrator/session-cmd", WS: "/ws/session-cmd/terminal"})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	client := srv.Client()

	var meta models.RunMeta
	if code := doJSON(t, client, http.MethodPost, srv.URL+"/api/orchestrator/session-cmd/run",
		`{"sessionId":1,"command":"sleep 60","tab":"cmd:1"}`, &meta); code != http.StatusOK {
		t.Fatalf("start=%d", code)
	}
	if code := doJSON(t, client, http.MethodPost, srv.URL+"/api/orchestrator/session-cmd/input",
		`{"sessionId":1,"runId":"`+meta.RunID+`","data":"secret\r"}`, &meta); code != http.StatusOK {
		t.Fatalf("input=%d", code)
	}
	if code := doJSON(t, client, http.MethodPost, srv.URL+"/api/orchestrator/session-cmd/stop",
		`{"sessionId":1,"runId":"`+meta.RunID+`"}`, &meta); code != http.StatusOK {
		t.Fatalf("stop=%d", code)
	}
	if meta.Status != cmdtypes.RunStatusStopped {
		t.Fatalf("status = %q", meta.Status)
	}
	select {
	case got := <-inputCh:
		if got != "secret\r" {
			t.Fatalf("input = %q", got)
		}
	case <-time.After(time.Second):
		t.Fatal("input not delivered")
	}
}

func TestTerminalWebSocket(t *testing.T) {
	release := make(chan struct{})
	var once sync.Once
	releaseRun := func() { once.Do(func() { close(release) }) }
	inputCh := make(chan string, 1)
	var ctlMu sync.Mutex
	var sizes [][2]uint16
	run := func(ctx context.Context, spec cmd.RunSpec) error {
		if spec.OnStart != nil {
			spec.OnStart(11)
		}
		if spec.OnOpen != nil {
			spec.OnOpen(testControl{record: func(cols, rows uint16) {
				ctlMu.Lock()
				sizes = append(sizes, [2]uint16{cols, rows})
				ctlMu.Unlock()
			}})
		}
		_, _ = spec.Raw.Write([]byte("hello\r\n"))
		_, _ = io.WriteString(spec.Stdout, "hello\n")
		go func() {
			buf := make([]byte, 256)
			n, _ := spec.Stdin.Read(buf)
			inputCh <- string(buf[:n])
		}()
		<-release
		_, _ = spec.Raw.Write([]byte("bye\r\n"))
		_, _ = io.WriteString(spec.Stdout, "bye\n")
		return nil
	}
	e, _ := newHTTPTestEngine(t, run)
	mux := http.NewServeMux()
	Register(mux, e, DefaultRoutes())
	srv := httptest.NewServer(mux)
	defer srv.Close()

	meta, err := e.Start(context.Background(), models.Target{SessionID: 1}, "long", "", "cmd:1")
	if err != nil {
		t.Fatal(err)
	}
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws/cmd/terminal?sessionId=1&runId=" + url.QueryEscape(meta.RunID)
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.WriteMessage(websocket.TextMessage, []byte("typed\r"))
	_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"resize","cols":90,"rows":30}`))

	var gotInput string
	select {
	case gotInput = <-inputCh:
	case <-time.After(time.Second):
		t.Fatal("ws input not delivered")
	}
	releaseRun()

	var output strings.Builder
	exited := false
	deadline := time.Now().Add(3 * time.Second)
	for !exited {
		_ = conn.SetReadDeadline(time.Now().Add(time.Second))
		mt, data, err := conn.ReadMessage()
		if err != nil {
			t.Fatalf("ws read: %v", err)
		}
		if mt == websocket.BinaryMessage {
			output.Write(data)
			continue
		}
		if strings.Contains(string(data), `"status":"exited"`) {
			exited = true
		}
		if time.Now().After(deadline) {
			t.Fatal("ws did not exit")
		}
	}
	// The backlog contains hello; bye is flushed before the exit frame.
	if !strings.Contains(output.String(), "hello") || !strings.Contains(output.String(), "bye") {
		t.Fatalf("output = %q", output.String())
	}
	if gotInput != "typed\r" {
		t.Fatalf("ws input = %q", gotInput)
	}
	ctlMu.Lock()
	gotSizes := append([][2]uint16(nil), sizes...)
	ctlMu.Unlock()
	if len(gotSizes) == 0 || gotSizes[len(gotSizes)-1] != [2]uint16{90, 30} {
		t.Fatalf("resize = %v", gotSizes)
	}
}

type testControl struct {
	record func(cols, rows uint16)
}

func (c testControl) Resize(cols, rows uint16) error {
	if c.record != nil {
		c.record(cols, rows)
	}
	return nil
}
