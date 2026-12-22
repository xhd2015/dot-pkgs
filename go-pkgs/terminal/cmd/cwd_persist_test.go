package cmd

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/xhd2015/dot-pkgs/go-pkgs/terminal/cmd/models"
)

func TestCwdStatePersistsHomeRelative(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	work := filepath.Join(home, "Projects", "xhd2015", "eluc")
	other := filepath.Join(home, "other")
	for _, dir := range []string{work, other} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	stateDir := filepath.Join(home, "data", "cmd", "scope")

	if err := writeCwdState(stateDir, models.CwdState{Cwd: work, Recent: []string{work, other}}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(cwdPath(stateDir))
	if err != nil {
		t.Fatal(err)
	}
	var stored models.CwdState
	if err := json.Unmarshal(raw, &stored); err != nil {
		t.Fatal(err)
	}
	if stored.Cwd != "~/Projects/xhd2015/eluc" {
		t.Fatalf("stored cwd = %q, raw = %s", stored.Cwd, raw)
	}
	wantRecent := []string{"~/Projects/xhd2015/eluc", "~/other"}
	if len(stored.Recent) != len(wantRecent) {
		t.Fatalf("stored recent = %v, raw = %s", stored.Recent, raw)
	}
	for i, want := range wantRecent {
		if stored.Recent[i] != want {
			t.Fatalf("stored recent[%d] = %q, want %q", i, stored.Recent[i], want)
		}
	}

	loaded := readCwdState(stateDir)
	if loaded.Cwd != work {
		t.Fatalf("loaded cwd = %q, want %q", loaded.Cwd, work)
	}
	if len(loaded.Recent) != 2 || loaded.Recent[0] != work || loaded.Recent[1] != other {
		t.Fatalf("loaded recent = %v", loaded.Recent)
	}
}

func TestCwdStateReadsLegacyAbsoluteAndFoldsOnWrite(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	work := filepath.Join(home, "Projects", "xhd2015", "eluc")
	outside := filepath.Join(t.TempDir(), "outside")
	stateDir := filepath.Join(home, "data", "cmd", "scope")
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(models.CwdState{Cwd: work, Recent: []string{work, outside}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cwdPath(stateDir), raw, 0o600); err != nil {
		t.Fatal(err)
	}

	state := readCwdState(stateDir)
	if state.Cwd != work || len(state.Recent) != 2 || state.Recent[0] != work || state.Recent[1] != outside {
		t.Fatalf("legacy state = %+v", state)
	}
	if err := writeCwdState(stateDir, state); err != nil {
		t.Fatal(err)
	}
	folded, err := os.ReadFile(cwdPath(stateDir))
	if err != nil {
		t.Fatal(err)
	}
	var stored models.CwdState
	if err := json.Unmarshal(folded, &stored); err != nil {
		t.Fatal(err)
	}
	if stored.Cwd != "~/Projects/xhd2015/eluc" {
		t.Fatalf("folded cwd = %q, raw = %s", stored.Cwd, folded)
	}
	if len(stored.Recent) != 2 || stored.Recent[0] != "~/Projects/xhd2015/eluc" || stored.Recent[1] != outside {
		t.Fatalf("folded recent = %v", stored.Recent)
	}
}

func TestEngineCwdPersistsHomeRelative(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	work := filepath.Join(home, "Projects", "xhd2015", "eluc")
	sub := filepath.Join(work, "sub")
	for _, dir := range []string{work, sub} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	dataDir := filepath.Join(home, "data")
	e := New(Options{
		DataDir:      func() (string, error) { return dataDir, nil },
		HistoryFiles: func() []string { return nil },
		Resolve: func(_ context.Context, target models.Target) (models.Scope, error) {
			return models.Scope{
				Key:        SessionKey("dsh", "s1"),
				SessionKey: "dsh\x00s1",
				Target:     target,
			}, nil
		},
		Workspace: func(context.Context, models.Scope) (string, error) { return work, nil },
		Run: func(_ context.Context, spec RunSpec) error {
			return nil
		},
	})
	target := models.Target{SessionID: 1}
	view, err := e.SetCwd(context.Background(), target, sub, false, "")
	if err != nil {
		t.Fatal(err)
	}
	if view.Cwd != sub {
		t.Fatalf("view cwd = %q, want %q", view.Cwd, sub)
	}
	dir := filepath.Join(dataDir, "cmd", SessionKey("dsh", "s1"))
	raw, err := os.ReadFile(cwdPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	var stored models.CwdState
	if err := json.Unmarshal(raw, &stored); err != nil {
		t.Fatal(err)
	}
	if stored.Cwd != "~/Projects/xhd2015/eluc/sub" {
		t.Fatalf("stored cwd = %q, raw = %s", stored.Cwd, raw)
	}
}
