package cmd

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xhd2015/dot-pkgs/go-pkgs/terminal/cmd/models"
)

// A directory the tab pinned that has gone is reported as itself — never
// silently replaced by the session workspace — so what the chip shows is what
// every request uses.
func TestPinnedCwdGoneIsReportedNotReplaced(t *testing.T) {
	e, _, workspace := testEngine(t, nil, nil)
	target := models.Target{SessionID: 1}
	gone := filepath.Join(workspace, "gone")
	if err := os.MkdirAll(gone, 0o700); err != nil {
		t.Fatal(err)
	}
	// Remember it first, so the view would otherwise carry it as a recent dir.
	if _, err := e.SetCwd(context.Background(), target, "gone", false, ""); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(gone); err != nil {
		t.Fatal(err)
	}

	view, err := e.Cwd(context.Background(), target, gone)
	if err != nil {
		t.Fatal(err)
	}
	if view.Cwd != gone {
		t.Fatalf("cwd = %q want the pinned %q", view.Cwd, gone)
	}
	if view.Available {
		t.Fatalf("a removed directory is reported available: %+v", view)
	}
	for _, item := range view.Recent {
		if item.Path == gone {
			t.Fatalf("recent offers the directory that has gone: %+v", view.Recent)
		}
	}

	cat, err := e.Commands(context.Background(), target, gone, "cmd:1")
	if err != nil {
		t.Fatal(err)
	}
	if cat.Cwd == nil || cat.Cwd.Cwd != gone || cat.Cwd.Available {
		t.Fatalf("catalog cwd = %+v", cat.Cwd)
	}

	if _, err := e.Start(context.Background(), target, "pwd", gone, "cmd:1"); err == nil || !strings.Contains(err.Error(), gone) {
		t.Fatalf("run in a gone directory = %v; want a refusal naming %q", err, gone)
	}
}

// A missing base does not block an absolute move: that is the reader's way out
// of a tab whose directory has gone.
func TestSetCwdFromMissingBase(t *testing.T) {
	e, _, workspace := testEngine(t, nil, nil)
	target := models.Target{SessionID: 1}
	gone := filepath.Join(workspace, "gone")
	if err := os.MkdirAll(gone, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(gone); err != nil {
		t.Fatal(err)
	}

	view, err := e.SetCwd(context.Background(), target, workspace, false, gone)
	if err != nil {
		t.Fatalf("absolute move from a gone base: %v", err)
	}
	if view.Cwd != workspace || !view.Available {
		t.Fatalf("view = %+v", view)
	}

	if _, err := e.SetCwd(context.Background(), target, "sub", false, gone); err == nil {
		t.Fatal("a relative move from a gone base must be refused")
	} else if !strings.Contains(err.Error(), gone) {
		t.Fatalf("refusal = %v; want the missing base named", err)
	}
	if _, err := e.SetCwd(context.Background(), target, "", true, gone); err == nil {
		t.Fatal("cd --main from a gone base must be refused")
	}
}

// A session's remembered directory is the reader's choice too: a directory that
// has gone is reported, not rewritten to the workspace behind their back.
func TestSessionCwdGoneIsNotRewritten(t *testing.T) {
	e, dataDir, workspace := testEngine(t, nil, nil)
	target := models.Target{SessionID: 1}
	gone := filepath.Join(workspace, "removed")
	if err := os.MkdirAll(gone, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := e.SetCwd(context.Background(), target, "removed", false, ""); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(gone); err != nil {
		t.Fatal(err)
	}

	view, err := e.Cwd(context.Background(), target, "")
	if err != nil {
		t.Fatal(err)
	}
	if view.Cwd != gone || view.Available {
		t.Fatalf("cwd = %+v; want the remembered directory, reported unavailable", view)
	}
	state := readCwdState(filepath.Join(dataDir, "cmd", SessionKey("dsh", "s1")))
	if state.Cwd != gone {
		t.Fatalf("cwd.json was rewritten to %q", state.Cwd)
	}
	if _, err := e.Start(context.Background(), target, "pwd", "", "cmd:1"); err == nil || !strings.Contains(err.Error(), gone) {
		t.Fatalf("run = %v; want a refusal naming %q", err, gone)
	}
	// The way out: an explicit move still writes the choice.
	if view, err := e.SetCwd(context.Background(), target, workspace, false, ""); err != nil || view.Cwd != workspace {
		t.Fatalf("explicit move = %+v %v", view, err)
	}
}
