package watch

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
)

// Event is one batch of changes, as the watcher saw them. At is when the last one
// arrived: the quiet window and the interval gate are both measured from timestamps, so
// no file is ever read or compared to decide whether something changed.
type Event struct {
	// Paths are the last few changed files, relative to the root. Only for logs and for
	// the command's environment: the decision itself needs nothing but At.
	Paths []string
	At    time.Time
}

// source is where change notifications come from. It is an interface so tests can drive
// the loop without a filesystem, and so a platform without fsnotify can supply its own.
type source interface {
	// Changed is signalled when files changed. Capacity one: a burst collapses into a
	// single wake-up, which is exactly how the quiet window wants to see it.
	Changed() <-chan struct{}
	// Drain returns the changes since the previous call and clears them.
	Drain() Event
	// Stats reports what is being watched, for the startup line.
	Stats() (files, dirs int)
	Close() error
}

// newSource is the production seam; tests replace it with a fake.
var newSource = newFsSource

const maxPendingPaths = 32

// fsSource watches a tree through fsnotify. Directories are watched for entries being
// created, renamed or removed; matching files are watched for writes, because on kqueue
// (macOS) a directory does not report changes to the contents of its files.
type fsSource struct {
	root    string
	match   Match
	skip    map[string]bool
	now     func() time.Time
	warnf   func(format string, args ...any)
	watcher *fsnotify.Watcher
	signal  chan struct{}

	mu      sync.Mutex
	pending []string
	seen    map[string]bool
	lastAt  time.Time

	files int
	dirs  int
}

func newFsSource(ctx context.Context, opts Options, warnf func(string, ...any)) (source, error) {
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	skip := opts.SkipDirs
	if len(skip) == 0 {
		skip = DefaultSkipDirs
	}
	s := &fsSource{
		root:    opts.Root,
		match:   opts.Match,
		skip:    make(map[string]bool, len(skip)),
		now:     now,
		warnf:   warnf,
		watcher: w,
		signal:  make(chan struct{}, 1),
		seen:    map[string]bool{},
	}
	for _, name := range skip {
		s.skip[name] = true
	}

	roots := make([]string, 0, len(opts.Include))
	for _, rel := range opts.Include {
		roots = append(roots, filepath.Join(opts.Root, rel))
	}
	if len(roots) == 0 {
		roots = []string{opts.Root}
	}
	for _, root := range roots {
		if err := s.addTree(root); err != nil {
			_ = w.Close()
			return nil, err
		}
	}
	go s.loop(ctx)
	return s, nil
}

// addTree watches every directory and every matching file under dir. A file that
// disappears mid-walk is not an error: watchers follow a tree that is being edited.
func (s *fsSource) addTree(dir string) error {
	return filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			// Dot directories are tool state (.git and friends), never build input.
			if path != dir && (s.skip[d.Name()] || strings.HasPrefix(d.Name(), ".")) {
				return filepath.SkipDir
			}
			s.add(path, true)
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		rel, relErr := s.rel(path)
		if relErr != nil {
			return nil
		}
		if s.match != nil && !s.match(rel) {
			return nil
		}
		s.add(path, false)
		return nil
	})
}

// add registers one path, counting it and reporting a failed watch once instead of
// failing the whole watcher: a tree can outgrow the file-descriptor budget.
func (s *fsSource) add(path string, isDir bool) {
	if err := s.watcher.Add(path); err != nil {
		s.warnf("cannot watch %s: %v", s.relOrRaw(path), err)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if isDir {
		s.dirs++
	} else {
		s.files++
	}
}

func (s *fsSource) loop(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-s.watcher.Events:
			if !ok {
				return
			}
			s.handle(ctx, ev)
		case err, ok := <-s.watcher.Errors:
			if !ok {
				return
			}
			s.warnf("watch error: %v", err)
		}
	}
}

func (s *fsSource) handle(ctx context.Context, ev fsnotify.Event) {
	// A new directory arrives with its contents possibly already written; watch the whole
	// subtree before reporting it, so its first edits are not missed.
	if ev.Op.Has(fsnotify.Create) {
		if info, err := os.Lstat(ev.Name); err == nil && info.IsDir() {
			if s.skip[info.Name()] || strings.HasPrefix(info.Name(), ".") {
				return
			}
			if err := s.addTree(ev.Name); err != nil {
				s.warnf("cannot watch %s: %v", s.relOrRaw(ev.Name), err)
			}
			s.emit(ev.Name)
			return
		}
	}
	rel, err := s.rel(ev.Name)
	if err != nil {
		return
	}
	if s.match != nil && !s.match(rel) {
		return
	}
	// An editor that saves atomically writes a new file and renames it over the old one,
	// so the watch dies with the replaced inode. Re-arm it for the next edit.
	if ev.Op.Has(fsnotify.Rename) || ev.Op.Has(fsnotify.Remove) {
		go s.rewatch(ctx, ev.Name)
	}
	s.emit(ev.Name)
}

// rewatch re-registers a file that was replaced or recreated, backing off while an
// editor finishes its write.
func (s *fsSource) rewatch(ctx context.Context, path string) {
	delay := 50 * time.Millisecond
	for i := 0; i < 5; i++ {
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
		if _, err := os.Lstat(path); err != nil {
			return
		}
		if err := s.watcher.Add(path); err == nil {
			return
		}
		delay *= 2
	}
}

// emit records the change and wakes the loop. Repeated changes before the loop drains
// them collapse into one wake-up carrying the last timestamp, so a save storm is one
// quiet window, not one per file.
func (s *fsSource) emit(path string) {
	rel, err := s.rel(path)
	if err != nil {
		return
	}
	s.mu.Lock()
	s.lastAt = s.now()
	if !s.seen[rel] {
		if len(s.pending) < maxPendingPaths {
			s.pending = append(s.pending, rel)
			s.seen[rel] = true
		}
	}
	s.mu.Unlock()
	select {
	case s.signal <- struct{}{}:
	default:
	}
}

func (s *fsSource) Changed() <-chan struct{} { return s.signal }

func (s *fsSource) Drain() Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := Event{Paths: append([]string(nil), s.pending...), At: s.lastAt}
	s.pending, s.seen = nil, map[string]bool{}
	return out
}

func (s *fsSource) Stats() (files, dirs int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.files, s.dirs
}

func (s *fsSource) Close() error { return s.watcher.Close() }

func (s *fsSource) rel(path string) (string, error) {
	rel, err := filepath.Rel(s.root, path)
	if err != nil {
		return "", err
	}
	return filepath.ToSlash(rel), nil
}

func (s *fsSource) relOrRaw(path string) string {
	if rel, err := s.rel(path); err == nil {
		return rel
	}
	return path
}
