package rebasehook

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}

func TestFindPrefersShellScriptThenRunShThenGo(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, filepath.FromSlash(HookPath))

	if hook := find(root, false); hook != nil {
		t.Fatalf("empty repository resolved %+v", hook)
	}

	write(t, dir+".sh", "#!/bin/sh\n", 0755)
	hook := find(root, false)
	if hook == nil || hook.Kind != KindShell || hook.Script != dir+".sh" {
		t.Fatalf("on-conflict.sh: %+v", hook)
	}
	if hook.Dir != filepath.Dir(dir+".sh") {
		t.Fatalf("shell resolver must run in its own directory, got %s", hook.Dir)
	}

	write(t, filepath.Join(dir, "run.sh"), "#!/bin/sh\n", 0755)
	write(t, filepath.Join(dir, "main.go"), "package main\n", 0644)
	if hook := find(root, false); hook.Kind != KindShell || !strings.HasSuffix(hook.Script, "on-conflict.sh") {
		t.Fatalf("run.sh and Go must not outrank on-conflict.sh: %+v", hook)
	}

	if err := os.Remove(dir + ".sh"); err != nil {
		t.Fatal(err)
	}
	hook = find(root, false)
	if hook == nil || hook.Kind != KindShell || hook.Script != filepath.Join(dir, "run.sh") {
		t.Fatalf("run.sh: %+v", hook)
	}
	if hook.Dir != dir {
		t.Fatalf("run.sh must run in its own directory, got %s", hook.Dir)
	}

	if err := os.Remove(filepath.Join(dir, "run.sh")); err != nil {
		t.Fatal(err)
	}
	hook = find(root, false)
	if hook == nil || hook.Kind != KindGo || hook.PkgDir != dir {
		t.Fatalf("go package: %+v", hook)
	}
	if hook.Dir != dir {
		t.Fatalf("go resolver must run in its package directory, got %s", hook.Dir)
	}
}

func TestFindIgnoresGoWithoutMainPackage(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, filepath.FromSlash(HookPath))

	write(t, filepath.Join(dir, "helper.go"), "package helper\n", 0644)
	if hook := find(root, false); hook != nil {
		t.Fatalf("a non-main package is not a resolver: %+v", hook)
	}

	// A broken file is not evidence of a resolver either: discovery reads only
	// the package clause and skips what it cannot parse.
	write(t, filepath.Join(dir, "broken.go"), "package\n", 0644)
	if hook := find(root, false); hook != nil {
		t.Fatalf("unparseable file resolved %+v", hook)
	}

	// Test files alone never make a resolver.
	if err := os.Remove(filepath.Join(dir, "helper.go")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "broken.go")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "main_test.go"), "package main\n", 0644)
	if hook := find(root, false); hook != nil {
		t.Fatalf("a test file is not a resolver: %+v", hook)
	}

	write(t, filepath.Join(dir, "resolve.go"), "// Package main resolves conflicts.\npackage main\n", 0644)
	if hook := find(root, false); hook == nil || hook.Kind != KindGo {
		t.Fatalf("package main: %+v", hook)
	}
}

func TestHasFlag(t *testing.T) {
	args := []string{"-i", "--onto", "origin/main", "abc123"}
	if hasFlag(args, "--abort") {
		t.Fatal("--abort is not in the args")
	}
	if !hasFlag(append(args, "--abort"), "--abort") {
		t.Fatal("--abort should be found")
	}
}

func TestMergeEnvLayersOverridesAndDefaults(t *testing.T) {
	base := []string{"A=1", "B=2"}
	overrides := []string{"B=overridden"}
	defaults := []string{"B=default", "C=3"}

	got := mergeEnv(base, overrides, defaults)
	want := map[string]string{"A": "1", "B": "overridden", "C": "3"}
	seen := map[string]bool{}
	for _, entry := range got {
		key, value, ok := strings.Cut(entry, "=")
		if !ok {
			t.Fatalf("entry %q has no value", entry)
		}
		if want[key] != value {
			t.Fatalf("%s=%s, want %s", key, value, want[key])
		}
		seen[key] = true
	}
	if len(seen) != len(want) {
		t.Fatalf("got %d keys, want %d: %v", len(seen), len(want), got)
	}
}

func TestOutputTailKeepsLastLines(t *testing.T) {
	text := "1\n2\n3\n4\n5"
	if got := lastLines(text, 2); got != "4\n5" {
		t.Fatalf("lastLines = %q", got)
	}
	if got := lastLines("only", 8); got != "only" {
		t.Fatalf("short text = %q", got)
	}
}
