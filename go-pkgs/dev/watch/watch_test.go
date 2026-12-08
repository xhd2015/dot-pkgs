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

func TestRunWaitsForQuietBeforeRunning(t *testing.T) {
	fake := useFake(t)
	r := newRecorder()
	opts := baseOptions(r)
	opts.Quiet = 120 * time.Millisecond

	startRun(t, opts, r.runner(false))
	r.waitLine(t, "watching")

	fake.fire("a.go")
	time.Sleep(40 * time.Millisecond)
	fake.fire("b.go") // a second save restarts the quiet window

	r.waitRuns(t, 1)
	time.Sleep(250 * time.Millisecond)
	if got := r.count(); got != 1 {
		t.Fatalf("a burst of two saves must produce one run, got %d", got)
	}
	r.mu.Lock()
	paths := r.events[0].Paths
	r.mu.Unlock()
	if len(paths) != 2 {
		t.Fatalf("the run must carry both changed paths, got %v", paths)
	}
}

func TestRunDoesNothingWithoutChanges(t *testing.T) {
	useFake(t)
	r := newRecorder()
	opts := baseOptions(r)
	opts.Quiet = 10 * time.Millisecond

	startRun(t, opts, r.runner(false))
	r.waitLine(t, "watching")
	time.Sleep(150 * time.Millisecond)
	if got := r.count(); got != 0 {
		t.Fatalf("no change means no run, got %d", got)
	}
}

func TestRunKeepsRunsApart(t *testing.T) {
	fake := useFake(t)
	r := newRecorder()
	opts := baseOptions(r)
	opts.Quiet = 10 * time.Millisecond
	opts.MinInterval = 400 * time.Millisecond

	startRun(t, opts, r.runner(false))
	r.waitLine(t, "watching")

	fake.fire("a.go")
	r.waitRuns(t, 1)
	fake.fire("b.go")
	r.waitRuns(t, 2)

	r.mu.Lock()
	end1, start2 := r.ends[0], r.starts[1]
	r.mu.Unlock()
	if gap := start2.Sub(end1); gap < 350*time.Millisecond {
		t.Fatalf("runs were %s apart, want about the 400ms interval measured from the end of run one", gap)
	}
}

func TestRunKeepsWatchingAfterAFailure(t *testing.T) {
	fake := useFake(t)
	r := newRecorder()
	opts := baseOptions(r)
	opts.Quiet = 10 * time.Millisecond

	startRun(t, opts, r.runner(true))
	r.waitLine(t, "watching")

	fake.fire("a.go")
	r.waitRuns(t, 1)
	fake.fire("b.go")
	r.waitRuns(t, 2)

	if !strings.Contains(r.stderr(), "warning: run failed") {
		t.Fatalf("a failed run must explain itself on stderr, got %q", r.stderr())
	}
}

func TestRunReturnsOnCancellation(t *testing.T) {
	fake := useFake(t)
	r := newRecorder()
	opts := baseOptions(r)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- Run(ctx, opts, r.runner(false)) }()
	r.waitLine(t, "watching")

	// A pending burst must not keep Run alive after cancellation.
	fake.fire("a.go")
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
