package cmd

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xhd2015/dot-pkgs/go-pkgs/terminal/cmd/models"
	cmdtypes "github.com/xhd2015/dot-pkgs/go-pkgs/terminal/cmd/types"
)

func testEngine(t *testing.T, run RunFunc, historyFiles []string) (*Engine, string, string) {
	t.Helper()
	dataDir := t.TempDir()
	workspace := t.TempDir()
	if run == nil {
		run = func(_ context.Context, spec RunSpec) error {
			if spec.OnStart != nil {
				spec.OnStart(42)
			}
			_, err := io.WriteString(spec.Stdout, spec.Line+"\n")
			return err
		}
	}
	e := New(Options{
		DataDir:      func() (string, error) { return dataDir, nil },
		HistoryFiles: func() []string { return historyFiles },
		Resolve: func(_ context.Context, target models.Target) (models.Scope, error) {
			if strings.TrimSpace(target.Dir) != "" {
				dir, err := ResolveDir(target.Dir)
				if err != nil {
					return models.Scope{}, err
				}
				return models.Scope{Key: DirKey(dir), FixedDir: dir, Target: target}, nil
			}
			if target.SessionID == 1 {
				return models.Scope{
					Key:        SessionKey("dsh", "s1"),
					SessionKey: "dsh\x00s1",
					Target:     target,
				}, nil
			}
			return models.Scope{}, errors.New("no such session")
		},
		Workspace: func(context.Context, models.Scope) (string, error) { return workspace, nil },
		Run:       run,
	})
	return e, dataDir, workspace
}

func follow(t *testing.T, e *Engine, target models.Target, runID string) (string, models.RunChunk) {
	t.Helper()
	var out strings.Builder
	cursor := int64(0)
	deadline := time.Now().Add(3 * time.Second)
	for {
		chunk, err := e.Read(context.Background(), target, runID, cursor)
		if err != nil {
			t.Fatal(err)
		}
		out.WriteString(chunk.Chunk)
		cursor = chunk.Cursor
		if chunk.Status != cmdtypes.RunStatusRunning {
			return out.String(), chunk
		}
		if time.Now().After(deadline) {
			t.Fatalf("run did not finish: %q", out.String())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestLegacyScopeKeysStayStable(t *testing.T) {
	if got := SessionKey("dsh", "s-cmd"); got != "0651ad6f786ebdbf" {
		t.Fatalf("session key = %q", got)
	}
	if got := DirKey("/tmp/example"); got != "dir-ed76b3a28af1bef5" {
		t.Fatalf("dir key = %q", got)
	}
}

func TestEngineRunLifecycleAndStorage(t *testing.T) {
	e, dataDir, _ := testEngine(t, nil, nil)
	target := models.Target{SessionID: 1}
	meta, err := e.Start(context.Background(), target, "echo hi", "", "cmd:1")
	if err != nil {
		t.Fatal(err)
	}
	out, chunk := follow(t, e, target, meta.RunID)
	if strings.TrimSpace(out) != "echo hi" {
		t.Fatalf("output = %q", out)
	}
	if chunk.Status != cmdtypes.RunStatusExited || chunk.ExitCode != 0 {
		t.Fatalf("chunk = %+v", chunk)
	}
	if chunk.PID != 42 {
		t.Fatalf("pid = %d", chunk.PID)
	}
	metaPath := filepath.Join(dataDir, "cmd", SessionKey("dsh", "s1"), meta.RunID, "meta.json")
	raw, err := os.ReadFile(metaPath)
	if err != nil {
		t.Fatalf("meta.json: %v", err)
	}
	if !strings.Contains(string(raw), `"status": "exited"`) || !strings.Contains(string(raw), `"runId"`) {
		t.Fatalf("meta.json = %s", raw)
	}
	if _, err := e.Read(context.Background(), target, "not-a-run-id", 0); err == nil {
		t.Fatal("bad run id accepted")
	}
}

func TestEngineInputAndStop(t *testing.T) {
	inputCh := make(chan string, 1)
	run := func(ctx context.Context, spec RunSpec) error {
		if spec.OnStart != nil {
			spec.OnStart(7)
		}
		go func() {
			data, _ := io.ReadAll(spec.Stdin)
			inputCh <- string(data)
		}()
		<-ctx.Done()
		return nil
	}
	e, _, _ := testEngine(t, run, nil)
	target := models.Target{SessionID: 1}
	meta, err := e.Start(context.Background(), target, "sleep 60", "", "cmd:1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.Input(context.Background(), target, meta.RunID, "secret\r"); err != nil {
		t.Fatal(err)
	}
	// Stop closes input, which lets the fake runner's ReadAll return.
	stopped, err := e.Stop(context.Background(), target, meta.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if stopped.Status != cmdtypes.RunStatusStopped {
		t.Fatalf("status = %q", stopped.Status)
	}
	select {
	case got := <-inputCh:
		if got != "secret\r" {
			t.Fatalf("input = %q", got)
		}
	case <-time.After(time.Second):
		t.Fatal("fake run did not receive input")
	}
}

func TestEngineTabsCatalogSuggestAndClear(t *testing.T) {
	history := filepath.Join(t.TempDir(), ".bash_history")
	if err := os.WriteFile(history, []byte("git status\nnpm test\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	e, _, _ := testEngine(t, nil, []string{history})
	target := models.Target{SessionID: 1}
	one, err := e.Start(context.Background(), target, "echo one", "", "cmd:1")
	if err != nil {
		t.Fatal(err)
	}
	follow(t, e, target, one.RunID)
	two, err := e.Start(context.Background(), target, "echo two", "", "cmd:2")
	if err != nil {
		t.Fatal(err)
	}
	follow(t, e, target, two.RunID)

	cat, err := e.Commands(context.Background(), target, "", "cmd:1")
	if err != nil {
		t.Fatal(err)
	}
	if len(cat.Recent) != 1 || cat.Recent[0].Command != "echo one" {
		t.Fatalf("cmd:1 recent = %+v", cat.Recent)
	}
	all, err := e.Commands(context.Background(), target, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(all.Recent) != 2 {
		t.Fatalf("all recent = %+v", all.Recent)
	}
	page, err := e.Suggest(context.Background(), target, "git", 0, 20, false, "", "cmd:1")
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) == 0 || page.Items[0].Command != "git status" {
		t.Fatalf("suggest = %+v", page.Items)
	}
	if _, err := e.Clear(context.Background(), target, "cmd:2"); err != nil {
		t.Fatal(err)
	}
	cat, err = e.Commands(context.Background(), target, "", "cmd:1")
	if err != nil {
		t.Fatal(err)
	}
	if len(cat.Recent) != 1 || cat.Recent[0].Command != "echo one" {
		t.Fatalf("clear touched cmd:1: %+v", cat.Recent)
	}
}

func TestEngineCwdAndDirectoryScope(t *testing.T) {
	e, _, workspace := testEngine(t, nil, nil)
	target := models.Target{SessionID: 1}
	view, err := e.Cwd(context.Background(), target, "")
	if err != nil {
		t.Fatal(err)
	}
	if view.Cwd != workspace {
		t.Fatalf("cwd = %q want %q", view.Cwd, workspace)
	}
	sub := filepath.Join(workspace, "sub")
	if err := os.MkdirAll(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := e.SetCwd(context.Background(), target, "sub", false, ""); err != nil {
		t.Fatal(err)
	}
	view, err = e.Cwd(context.Background(), target, "")
	if err != nil || view.Cwd != sub {
		t.Fatalf("cwd after cd = %q %v", view.Cwd, err)
	}

	dirTarget := models.Target{Dir: sub}
	dirView, err := e.SetCwd(context.Background(), dirTarget, ".", false, "")
	if err != nil || dirView.Cwd != sub {
		t.Fatalf("dir-keyed cwd = %+v %v", dirView, err)
	}
}

func TestEngineAbandonedRunAfterRestart(t *testing.T) {
	e, dataDir, _ := testEngine(t, nil, nil)
	scopeDir := filepath.Join(dataDir, "cmd", SessionKey("dsh", "s1"))
	runID := "20261209-063124-282415000-b65e"
	if err := os.MkdirAll(filepath.Join(scopeDir, runID), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := writeJSONFile(filepath.Join(scopeDir, runID, "meta.json"), models.RunMeta{
		RunID: runID, Command: "sleep 60", StartedAt: time.Now().UTC().Format(time.RFC3339),
		Status: cmdtypes.RunStatusRunning, Tab: "cmd:1",
	}); err != nil {
		t.Fatal(err)
	}
	chunk, err := e.Read(context.Background(), models.Target{SessionID: 1}, runID, 0)
	if err != nil {
		t.Fatal(err)
	}
	if chunk.Status != cmdtypes.RunStatusAbandoned {
		t.Fatalf("status = %q", chunk.Status)
	}
}

func TestShellPolicy(t *testing.T) {
	dir := t.TempDir()
	bash := filepath.Join(dir, "bash")
	zsh := filepath.Join(dir, "zsh")
	nonExec := filepath.Join(dir, "bash-noexec")
	if err := os.WriteFile(bash, []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(zsh, []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(nonExec, []byte("#!/bin/sh\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cases := []struct{ name, shell, want string }{
		{"unset", "", "/bin/bash"},
		{"relative", "bash", "/bin/bash"},
		{"fish", "/usr/bin/fish", "/bin/bash"},
		{"bash", bash, bash},
		{"zsh", zsh, zsh},
		{"not executable", nonExec, "/bin/bash"},
	}
	for _, tc := range cases {
		if got := shellPolicy(tc.shell); got != tc.want {
			t.Fatalf("%s: policy(%q)=%q want %q", tc.name, tc.shell, got, tc.want)
		}
	}
}

func TestParseShellHistory(t *testing.T) {
	bash := "#100\nls\n#200\ncd foo\n#300\nls\n"
	got := parseShellHistory([]byte(bash))
	if len(got) != 2 || got[0].command != "ls" || got[1].command != "cd foo" {
		t.Fatalf("bash = %+v", got)
	}
	if got[0].at.Unix() != 300 || got[1].at.Unix() != 200 {
		t.Fatalf("bash times = %v %v", got[0].at.Unix(), got[1].at.Unix())
	}
	zsh := ": 100:0;git status\n: 200:0;wrk --bring dot-pkgs\n: 300:0;git status\n"
	got = parseShellHistory([]byte(zsh))
	if len(got) != 2 || got[0].command != "git status" || got[1].command != "wrk --bring dot-pkgs" {
		t.Fatalf("zsh = %+v", got)
	}
	raw := "echo one\n\n# just a comment\necho two \\\n  --flag\necho three\n"
	got = parseShellHistory([]byte(raw))
	if len(got) != 2 || got[0].command != "echo three" || got[1].command != "echo one" {
		t.Fatalf("skip/multiline = %+v", got)
	}
	unmeta := ": 1:0;echo " + string([]byte{0x83, '~' ^ 0x20}) + "\n"
	got = parseShellHistory([]byte(unmeta))
	if len(got) != 1 || got[0].command != "echo ~" {
		t.Fatalf("unmeta = %+v", got)
	}
}

func TestLogWriterCapAndChunkLimit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "out.log")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	writer := &cmdLogWriter{file: file}
	chunk := []byte(strings.Repeat("x", 64<<10))
	for written := 0; written < 2*cmdtypes.LogLimit; written += len(chunk) {
		if _, err := writer.Write(chunk); err != nil {
			t.Fatal(err)
		}
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() != cmdtypes.LogLimit {
		t.Fatalf("log size = %d, want %d", info.Size(), cmdtypes.LogLimit)
	}
	if size, truncated := writer.state(); size != cmdtypes.LogLimit || !truncated {
		t.Fatalf("state = %d %v", size, truncated)
	}
}

func TestTerminalHubBacklogResizeAndHistory(t *testing.T) {
	hub := newCmdTerminal()
	if n, err := hub.Write([]byte("first\r\n")); err != nil || n != 7 {
		t.Fatalf("write = %d, %v", n, err)
	}
	backlog, sub, ok := hub.attach()
	if !ok || string(backlog) != "first\r\n" {
		t.Fatalf("backlog=%q ok=%v", backlog, ok)
	}
	control := &recordingPtyControl{}
	hub.setControl(control)
	if err := hub.resize(90, 30); err != nil {
		t.Fatal(err)
	}
	if control.last != [2]uint16{90, 30} {
		t.Fatalf("resize = %v", control.last)
	}
	if _, err := hub.Write([]byte("second")); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-sub.chunks:
		if string(got) != "second" {
			t.Fatalf("chunk = %q", got)
		}
	case <-time.After(time.Second):
		t.Fatal("live output not fanned out")
	}
	hub.finish()
	select {
	case <-sub.done:
	default:
		t.Fatal("finish did not close subscriber")
	}
	if _, _, ok := hub.attach(); ok {
		t.Fatal("attach after finish succeeded")
	}

	var history []byte
	part := []byte(strings.Repeat("x", 100))
	for i := 0; i < cmdtypes.TerminalHistoryBytes/len(part)+5; i++ {
		history = appendCmdTerminalHistory(history, part)
	}
	if len(history) != cmdtypes.TerminalHistoryBytes {
		t.Fatalf("history length = %d", len(history))
	}
	history = appendCmdTerminalHistory(history, []byte("TAIL"))
	if len(history) != cmdtypes.TerminalHistoryBytes || !strings.HasSuffix(string(history), "TAIL") {
		t.Fatalf("tail lost")
	}
}

type recordingPtyControl struct {
	last [2]uint16
}

func (c *recordingPtyControl) Resize(cols, rows uint16) error {
	c.last = [2]uint16{cols, rows}
	return nil
}

// Ensure the Engine does not share state across instances.
func TestEngineInstancesAreIsolated(t *testing.T) {
	e1, _, _ := testEngine(t, nil, nil)
	e2, _, _ := testEngine(t, nil, nil)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(e *Engine) {
			defer wg.Done()
			meta, err := e.Start(context.Background(), models.Target{SessionID: 1}, "echo hi", "", "cmd:1")
			if err != nil {
				t.Error(err)
				return
			}
			follow(t, e, models.Target{SessionID: 1}, meta.RunID)
		}([]*Engine{e1, e2}[i])
	}
	wg.Wait()
}
