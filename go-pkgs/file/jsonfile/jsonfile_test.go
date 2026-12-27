package jsonfile

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSaveWritesIndentedJSONAtomically(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nested", "data")
	path := filepath.Join(dir, "store.json")
	value := map[string]any{"version": 2, "items": []string{"a", "b"}}
	if err := Save(path, value); err != nil {
		t.Fatalf("Save: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	const want = "{\n  \"items\": [\n    \"a\",\n    \"b\"\n  ],\n  \"version\": 2\n}\n"
	if string(data) != want {
		t.Fatalf("saved content:\n%s\nwant:\n%s", data, want)
	}
	var decoded map[string]any
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("decode saved JSON: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Fatalf("saved mode = %o, want 600", got)
	}
	dirInfo, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := dirInfo.Mode().Perm(); got != 0o700 {
		t.Fatalf("created dir mode = %o, want 700", got)
	}
	leftovers, err := filepath.Glob(filepath.Join(dir, "store.json.tmp*"))
	if err != nil {
		t.Fatal(err)
	}
	if len(leftovers) != 0 {
		t.Fatalf("temporary files left behind: %v", leftovers)
	}
}

func TestSaveReplacesExistingContent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "store.json")
	if err := os.WriteFile(path, []byte(`{"old":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Save(path, map[string]int{"version": 1}); err != nil {
		t.Fatalf("Save: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "{\n  \"version\": 1\n}\n" {
		t.Fatalf("replaced content = %q", data)
	}
	leftovers, err := filepath.Glob(filepath.Join(dir, "store.json.tmp*"))
	if err != nil {
		t.Fatal(err)
	}
	if len(leftovers) != 0 {
		t.Fatalf("temporary files left behind: %v", leftovers)
	}
}

func TestSaveEncodeErrorLeavesTargetUntouched(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "store.json")
	const old = `{"old":true}`
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	err := Save(path, make(chan int))
	if err == nil {
		t.Fatal("Save succeeded for an unsupported value")
	}
	if !strings.Contains(err.Error(), "encode "+path) {
		t.Fatalf("error = %v", err)
	}
	data, readErr := os.ReadFile(path)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(data) != old {
		t.Fatalf("target changed on encode failure: %q", data)
	}
}

func TestSaveReportsDirectoryError(t *testing.T) {
	dir := t.TempDir()
	blocker := filepath.Join(dir, "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(blocker, "store.json")
	err := Save(path, map[string]int{"version": 1})
	if err == nil {
		t.Fatal("Save succeeded below a regular file")
	}
	if !strings.Contains(err.Error(), "write "+path) {
		t.Fatalf("error = %v", err)
	}
}
