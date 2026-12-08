package watch

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeSource stands in for fsnotify: the test decides exactly when a change happened, so
// the timing rules can be exercised without touching a filesystem.
type fakeSource struct {
	signal chan struct{}
	closed chan struct{}

	mu    sync.Mutex
	paths []string
	at    time.Time
}

func newFakeSource() *fakeSource {
	return &fakeSource{signal: make(chan struct{}, 1), closed: make(chan struct{})}
}

func (f *fakeSource) Changed() <-chan struct{} { return f.signal }

func (f *fakeSource) Drain() Event {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := Event{Paths: append([]string(nil), f.paths...), At: f.at}
	f.paths = nil
	return out
}

func (f *fakeSource) Stats() (files, dirs int) { return 0, 0 }

func (f *fakeSource) Close() error {
	select {
	case <-f.closed:
	default:
		close(f.closed)
	}
	return nil
}

func (f *fakeSource) fire(paths ...string) {
	f.mu.Lock()
	f.paths = append(f.paths, paths...)
	f.at = time.Now()
	f.mu.Unlock()
	select {
	case f.signal <- struct{}{}:
	default:
	}
}

// useFake installs the fake source for one test and restores the real one afterwards.
// Tests in this package do not run in parallel, so a package-level seam is enough.
func useFake(t *testing.T) *fakeSource {
	t.Helper()
	fake := newFakeSource()
	previous := newSource
	newSource = func(context.Context, Options, func(string, ...any)) (source, error) { return fake, nil }
	t.Cleanup(func() { newSource = previous })
	return fake
}

// recorder collects the runs and the output the watcher produces.
type recorder struct {
	mu     sync.Mutex
	events []Event
	starts []time.Time
	ends   []time.Time
	out    bytes.Buffer
	errOut bytes.Buffer
	lines  chan string
}

func newRecorder() *recorder { return &recorder{lines: make(chan string, 256)} }

func (r *recorder) logf(format string, args ...any) {
	line := fmt.Sprintf(format, args...)
	r.mu.Lock()
	r.out.WriteString(line + "\n")
	r.mu.Unlock()
	select {
	case r.lines <- line:
	default:
	}
}

func (r *recorder) runner(fail bool) Runner {
	return func(_ context.Context, ev Event) error {
		r.mu.Lock()
		r.events = append(r.events, ev)
		r.starts = append(r.starts, time.Now())
		r.mu.Unlock()
		if fail {
			return fmt.Errorf("boom")
		}
		r.mu.Lock()
		r.ends = append(r.ends, time.Now())
		r.mu.Unlock()
		return nil
	}
}

func (r *recorder) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.events)
}

func (r *recorder) event(i int) Event {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.events[i]
}

func (r *recorder) stderr() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.errOut.String()
}

func (r *recorder) waitLine(t *testing.T, want string) {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case line := <-r.lines:
			if strings.Contains(line, want) {
				return
			}
		case <-deadline:
			t.Fatalf("timed out waiting for a line containing %q", want)
		}
	}
}

func (r *recorder) waitRuns(t *testing.T, want int) {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for r.count() < want {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %d runs, saw %d", want, r.count())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func baseOptions(r *recorder) Options {
	return Options{
		Root:   "/ignored/with-a-fake-source",
		Stdout: &bytes.Buffer{},
		Stderr: &r.errOut,
		Logf:   r.logf,
		Now:    time.Now,
	}
}

func startRun(t *testing.T, opts Options, run Runner) (context.CancelFunc, chan error) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- Run(ctx, opts, run) }()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Errorf("Run did not stop after cancellation")
		}
	})
	return cancel, done
}

// Starting the watcher is itself the first change: a merge or a pull happened while nothing
// was watching, so the tree on disk is what should be installed.
func TestRunRunsOnceAtStartup(t *testing.T) {
	useFake(t)
	r := newRecorder()
	opts := baseOptions(r)
	opts.Quiet = 100 * time.Millisecond

	startRun(t, opts, r.runner(false))
	r.waitLine(t, "watching")
	r.waitRuns(t, 1)

	ev := r.event(0)
	if !ev.Startup {
		t.Fatalf("the first run must be marked as the startup run: %+v", ev)
	}
	if len(ev.Paths) != 0 {
		t.Fatalf("a startup run reacts to no path, got %v", ev.Paths)
	}
	time.Sleep(250 * time.Millisecond)
	if got := r.count(); got != 1 {
		t.Fatalf("no change means no second run, got %d", got)
	}
}

// A real change during the startup window takes over: the run is then about that file, and
// it happens one quiet window after the change, not after the start.
func TestRunStartupIsRescheduledByAChange(t *testing.T) {
	fake := useFake(t)
	r := newRecorder()
	opts := baseOptions(r)
	opts.Quiet = 150 * time.Millisecond

	startRun(t, opts, r.runner(false))
	r.waitLine(t, "watching")
	fake.fire("a.go")

	r.waitRuns(t, 1)
	ev := r.event(0)
	if ev.Startup {
		t.Fatalf("a change during the startup window makes it an ordinary run: %+v", ev)
	}
	if len(ev.Paths) != 1 || ev.Paths[0] != "a.go" {
		t.Fatalf("paths = %v, want a.go", ev.Paths)
	}
	time.Sleep(300 * time.Millisecond)
	if got := r.count(); got != 1 {
		t.Fatalf("a burst of one save must produce one run, got %d", got)
	}
}

func TestRunRunsOnChangeAfterTheStartupRun(t *testing.T) {
	fake := useFake(t)
	r := newRecorder()
	opts := baseOptions(r)
	opts.Quiet = 10 * time.Millisecond

	startRun(t, opts, r.runner(false))
	r.waitLine(t, "watching")
	r.waitRuns(t, 1)

	fake.fire("b.go")
	r.waitRuns(t, 2)

	if !r.event(0).Startup {
		t.Fatalf("run 1 is the startup run")
	}
	second := r.event(1)
	if second.Startup {
		t.Fatalf("run 2 reacts to an edit, not to the start: %+v", second)
	}
	if len(second.Paths) != 1 || second.Paths[0] != "b.go" {
		t.Fatalf("paths = %v, want b.go", second.Paths)
	}
}

// The quiet window is the only guard: two runs close together are allowed as soon as the
// tree settles twice.
func TestRunRunsAgainAsSoonAsTheTreeSettlesAgain(t *testing.T) {
	fake := useFake(t)
	r := newRecorder()
	opts := baseOptions(r)
	opts.Quiet = 10 * time.Millisecond

	startRun(t, opts, r.runner(false))
	r.waitLine(t, "watching")
	r.waitRuns(t, 1)

	// Fire again immediately: the second run must not wait for any coarser rate limit.
	fake.fire("c.go")
	r.waitRuns(t, 2)

	r.mu.Lock()
	end1, start2 := r.ends[0], r.starts[1]
	r.mu.Unlock()
	if gap := start2.Sub(end1); gap > 250*time.Millisecond {
		t.Fatalf("the second run waited %s after the first: the quiet window is the only guard", gap)
	}
}

func TestRunKeepsWatchingAfterAFailure(t *testing.T) {
	fake := useFake(t)
	r := newRecorder()
	opts := baseOptions(r)
	opts.Quiet = 10 * time.Millisecond

	startRun(t, opts, r.runner(true))
	r.waitLine(t, "watching")
	r.waitRuns(t, 1)

	fake.fire("a.go")
	r.waitRuns(t, 2)

	if !strings.Contains(r.stderr(), "warning: run failed") {
		t.Fatalf("a failed run must explain itself on stderr, got %q", r.stderr())
	}
}

func TestRunReturnsOnCancellation(t *testing.T) {
	useFake(t)
	r := newRecorder()
	opts := baseOptions(r)
	opts.Quiet = 5 * time.Second

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- Run(ctx, opts, r.runner(false)) }()
	r.waitLine(t, "watching")

	// A pending startup run must not keep Run alive after cancellation.
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run returned %v, want nil on cancellation", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Run ignored cancellation")
	}
}

func TestRunRejectsBadOptions(t *testing.T) {
	if err := Run(context.Background(), Options{Root: t.TempDir()}, nil); err == nil {
		t.Fatal("a nil runner must be rejected")
	}
	if err := Run(context.Background(), Options{}, func(context.Context, Event) error { return nil }); err == nil {
		t.Fatal("an empty root must be rejected")
	}
}
