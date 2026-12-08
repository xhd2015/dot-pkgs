package watch

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// startSource starts the real fsnotify source on a temp tree. The waits are generous
// because the test waits on the operating system, not on our own timers.
func startSource(t *testing.T, root string, tweak ...func(*Options)) *fsSource {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	opts := Options{Root: root}
	for _, fn := range tweak {
		fn(&opts)
	}
	var mu sync.Mutex
	var warnings []string
	src, err := newFsSource(ctx, opts, func(format string, args ...any) {
		mu.Lock()
		warnings = append(warnings, fmt.Sprintf(format, args...))
		mu.Unlock()
	})
	if err != nil {
		t.Fatalf("newFsSource: %v", err)
	}
	t.Cleanup(func() { _ = src.Close() })
	return src.(*fsSource)
}

func write(t *testing.T, root, rel, body string) {
	t.Helper()
	path := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("write %s: %v", rel, err)
	}
}

func awaitChange(t *testing.T, s *fsSource, what string) Event {
	t.Helper()
	select {
	case <-s.Changed():
		return s.Drain()
	case <-time.After(5 * time.Second):
		t.Fatalf("no change reported for %s", what)
		return Event{}
	}
}

func expectNoChange(t *testing.T, s *fsSource, what string) {
	t.Helper()
	select {
	case <-s.Changed():
		t.Fatalf("unexpected change for %s: %v", what, s.Drain().Paths)
	case <-time.After(400 * time.Millisecond):
	}
}

func TestSourceReportsAWrite(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.go", "package a\n")
	s := startSource(t, root)

	write(t, root, "a.go", "package a // edited\n")
	ev := awaitChange(t, s, "an edited file")
	if len(ev.Paths) == 0 || !strings.HasSuffix(ev.Paths[0], "a.go") {
		t.Fatalf("paths = %v, want a.go", ev.Paths)
	}
	if ev.At.IsZero() {
		t.Fatal("the event must carry the time it arrived, which is what the gate reads")
	}
}

func TestSourceIgnoresUnmatchedFiles(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.go", "package a\n")
	write(t, root, "notes.md", "docs\n")
	s := startSource(t, root, func(o *Options) {
		o.Match = func(rel string) bool { return strings.HasSuffix(rel, ".go") }
	})

	write(t, root, "notes.md", "docs changed\n")
	expectNoChange(t, s, "an unmatched file")
	write(t, root, "a.go", "package a // edited\n")
	awaitChange(t, s, "a matched file")
}

func TestSourceIgnoresSkippedDirs(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.go", "package a\n")
	write(t, root, "node_modules/dep/index.js", "x\n")
	s := startSource(t, root)

	write(t, root, "node_modules/dep/index.js", "changed\n")
	expectNoChange(t, s, "a file under a skipped directory")
}

func TestSourceWatchesANewDirectory(t *testing.T) {
	root := t.TempDir()
	s := startSource(t, root)

	write(t, root, "sub/new.go", "package sub\n")
	awaitChange(t, s, "a new directory")

	// The file inside the new directory must be watched in its own right, or the next
	// edit to it would be invisible.
	time.Sleep(100 * time.Millisecond)
	write(t, root, "sub/new.go", "package sub // edited\n")
	awaitChange(t, s, "an edit inside a new directory")
}

// An editor that saves atomically writes a temp file and renames it over the target, which
// kills the watch that was attached to the replaced file. The next edit must still arrive.
func TestSourceRewatchesAfterAnAtomicSave(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.go", "package a\n")
	s := startSource(t, root, func(o *Options) {
		o.Match = func(rel string) bool { return strings.HasSuffix(rel, ".go") }
	})

	write(t, root, "a.go.tmp", "package a // atomic\n")
	if err := os.Rename(filepath.Join(root, "a.go.tmp"), filepath.Join(root, "a.go")); err != nil {
		t.Fatalf("rename: %v", err)
	}
	awaitChange(t, s, "an atomic save")

	// Give rewatch its first attempt before editing the replacement in place.
	time.Sleep(300 * time.Millisecond)
	write(t, root, "a.go", "package a // in place\n")
	awaitChange(t, s, "an in-place edit after an atomic save")
}

func TestSourceCountsWhatItWatches(t *testing.T) {
	root := t.TempDir()
	write(t, root, "src/a.go", "package a\n")
	write(t, root, "src/b.txt", "b\n")
	s := startSource(t, root, func(o *Options) {
		o.Match = func(rel string) bool { return strings.HasSuffix(rel, ".go") }
	})
	files, dirs := s.Stats()
	if files != 1 {
		t.Fatalf("files = %d, want 1 matched file", files)
	}
	if dirs < 2 {
		t.Fatalf("dirs = %d, want the root and src", dirs)
	}
}

func TestSourceUsesTheInjectedClock(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.go", "package a\n")
	fixed := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	s := startSource(t, root, func(o *Options) { o.Now = func() time.Time { return fixed } })

	write(t, root, "a.go", "package a // edited\n")
	if ev := awaitChange(t, s, "an edited file"); !ev.At.Equal(fixed) {
		t.Fatalf("At = %s, want the injected clock", ev.At)
	}
}
