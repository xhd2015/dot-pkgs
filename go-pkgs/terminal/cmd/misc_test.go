package cmd

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/xhd2015/dot-pkgs/go-pkgs/terminal/cmd/models"
	cmdtypes "github.com/xhd2015/dot-pkgs/go-pkgs/terminal/cmd/types"
)

func TestExpandDirHomeAndEnv(t *testing.T) {
	root := t.TempDir()
	t.Setenv("X", root)
	got, err := expandDir("$X", "")
	if err != nil || got != filepath.Clean(root) {
		t.Fatalf("expand $X: %q %v", got, err)
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	got, err = expandDir("~", "")
	if err != nil || got != filepath.Clean(home) {
		t.Fatalf("expand ~: %q %v HOME=%s", got, err, home)
	}
}

func TestPathEntries(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "src", "api"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "src", "main.go"), []byte("package main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, _ := pathEntriesCount(root, "src", true)
	if len(got) != 1 || got[0].Source != "dir" || got[0].Command != "src" {
		t.Fatalf("cd dirs %+v", got)
	}
	if err := os.MkdirAll(filepath.Join(root, "cmd", "server"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "cmd", "main.go"), []byte("package main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, _ = pathEntriesCount(root, "./cmd/", false)
	var dirs, files int
	for _, item := range got {
		if item.Source == "dir" {
			dirs++
			if item.Command != "./cmd/server" {
				t.Fatalf("dir %q", item.Command)
			}
		}
		if item.Source == "file" {
			files++
			if item.Command != "./cmd/main.go" {
				t.Fatalf("file %q", item.Command)
			}
		}
	}
	if dirs != 1 || files != 1 {
		t.Fatalf("entries %+v", got)
	}
}

func TestPathSuggestionsForCd(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "src"), 0o700); err != nil {
		t.Fatal(err)
	}
	items, _, ok := pathSuggestions(root, "cd s", true)
	if !ok || len(items) == 0 || items[0].Command != "src" || items[0].Source != "dir" {
		t.Fatalf("cd suggestions = %+v ok=%v", items, ok)
	}
	items, _, ok = pathSuggestions(root, "cd --m", true)
	if !ok || len(items) == 0 || items[0].Command != "cd --main" {
		t.Fatalf("cd --main suggestions = %+v ok=%v", items, ok)
	}
}

func TestNormalizeTabAndMatches(t *testing.T) {
	for _, tc := range []struct{ raw, want string }{
		{"", ""},
		{"cmd:1", "cmd:1"},
		{" cmd:2 ", "cmd:2"},
		{"cmd:007", "cmd:7"},
		{"cmd:1@/tmp/wt", "cmd:1"},
		{"cmd:0", ""},
		{"cmd:Cmd", ""},
		{"files:1", ""},
	} {
		if got := normalizeTab(tc.raw); got != tc.want {
			t.Fatalf("normalizeTab(%q)=%q want %q", tc.raw, got, tc.want)
		}
	}
	for _, tc := range []struct {
		runTab, tab string
		want        bool
	}{
		{"", "", true},
		{"cmd:2", "", true},
		{"", cmdtypes.TabFirst, true},
		{"cmd:1", cmdtypes.TabFirst, true},
		{"cmd:2", cmdtypes.TabFirst, false},
		{"cmd:2", "cmd:2", true},
		{"cmd:1", "cmd:2", false},
	} {
		if got := tabMatches(tc.runTab, tc.tab); got != tc.want {
			t.Fatalf("tabMatches(%q,%q)=%v want %v", tc.runTab, tc.tab, got, tc.want)
		}
	}
}

func TestDefaultHistoryFilesPrefersHISTFILE(t *testing.T) {
	home := t.TempDir()
	histfile := filepath.Join(home, ".zsh_history")
	files := defaultHistoryFiles(Options{
		Getenv: func(key string) string {
			if key == "HISTFILE" {
				return histfile
			}
			return ""
		},
		HomeDir: func() (string, error) { return home, nil },
	})()
	if len(files) != 2 || files[0] != histfile || files[1] != filepath.Join(home, ".bash_history") {
		t.Fatalf("history files = %q", files)
	}
}

func TestRecentRunsFiltersTabBeforeLimit(t *testing.T) {
	e, _, _ := testEngine(t, nil, nil)
	dir := t.TempDir()
	write := func(id, tab, command string) {
		runDir := filepath.Join(dir, id)
		if err := os.MkdirAll(runDir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := writeJSONFile(filepath.Join(runDir, "meta.json"), models.RunMeta{
			RunID: id, Command: command, StartedAt: time.Now().UTC().Format(time.RFC3339),
			Status: cmdtypes.RunStatusExited, Tab: tab,
		}); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 2; i++ {
		write(fmt.Sprintf("20240101-000000-%09d-abcd", i), "cmd:1", "old "+strconv.Itoa(i))
	}
	for i := 0; i < cmdtypes.RecentLimit+2; i++ {
		write(fmt.Sprintf("20240102-000000-%09d-abcd", 100000000+i), "cmd:2", "newer "+strconv.Itoa(i))
	}
	first := e.recentRuns(dir, "cmd:1")
	if len(first) != 2 {
		t.Fatalf("cmd:1 recent=%d", len(first))
	}
	second := e.recentRuns(dir, "cmd:2")
	if len(second) != cmdtypes.RecentLimit {
		t.Fatalf("cmd:2 recent=%d want %d", len(second), cmdtypes.RecentLimit)
	}
	all := e.recentRuns(dir, "")
	if len(all) != cmdtypes.RecentLimit || all[0].Command != second[0].Command {
		t.Fatalf("all recent=%d first=%q", len(all), all[0].Command)
	}
}

func TestMainCheckoutFor(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	root := t.TempDir()
	main := filepath.Join(root, "repo")
	if err := os.MkdirAll(main, 0o755); err != nil {
		t.Fatal(err)
	}
	runGit(t, main, "init", "-q")
	runGit(t, main, "config", "user.email", "test@example.com")
	runGit(t, main, "config", "user.name", "Test")
	if err := os.WriteFile(filepath.Join(main, "a.txt"), []byte("a\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runGit(t, main, "add", "a.txt")
	runGit(t, main, "commit", "-q", "-m", "init")
	linked := filepath.Join(root, "wt")
	runGit(t, main, "worktree", "add", "-q", "-b", "feat", linked)
	got, err := cmdMainCheckoutFor(linked)
	if err != nil || !samePath(got, main) {
		t.Fatalf("linked -> %q %v, want %q", got, err, main)
	}
	got, err = cmdMainCheckoutFor(main)
	if err != nil || !samePath(got, main) {
		t.Fatalf("main -> %q %v", got, err)
	}
	sub := filepath.Join(main, "nested")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	got, err = cmdMainCheckoutFor(sub)
	if err != nil || !samePath(got, sub) {
		t.Fatalf("main subdir -> %q %v", got, err)
	}
	plain := t.TempDir()
	if _, err := cmdMainCheckoutFor(plain); err == nil || !strings.Contains(err.Error(), "not inside a Git checkout") {
		t.Fatalf("plain dir err = %v", err)
	}
}

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}
