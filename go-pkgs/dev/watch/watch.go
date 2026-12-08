// Package watch runs a command when a tree changes, guarded by one rule: the change has to
// settle. A quiet window is enough to turn a burst of saves into a single run, so there is
// no coarser rate limit on top.
//
// Nothing is ever diffed: change notifications carry the time they arrived, and the rule is
// decided from those timestamps alone. The tree is watched through fsnotify (directories for
// entries, matching files for writes), so an idle watcher costs nothing. The child process
// group, the single-flight rule and the failure policy live here too, so every project in
// the repository behaves the same way.
//
// The first run happens by itself: starting a watcher after a merge, a pull or a checkout
// would otherwise leave the installed binary stale until the next edit.
package watch

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"
)

// Match decides whether one file is an input worth reacting to. rel is slash-separated and
// relative to the watcher's root. A nil Match watches every regular file.
//
// It takes only the path on purpose: deciding from the name costs nothing, while reading
// the file would turn every notification into filesystem work.
type Match func(rel string) bool

// Options configures Run. Only Root is required.
type Options struct {
	// Root is the directory the run happens in and the reference for Include.
	Root string
	// Include narrows the watch to these sub-roots (relative to Root). Empty watches Root.
	Include []string
	// Match selects the files worth reacting to; nil reacts to every file.
	Match Match
	// SkipDirs replaces DefaultSkipDirs when non-empty.
	SkipDirs []string

	// Quiet is how long the tree must be still after the last change, including the start
	// itself. Zero disables it.
	Quiet time.Duration

	// Stdout and Stderr default to the process's own.
	Stdout, Stderr io.Writer
	// Logf receives the watcher's progress lines. Nil writes them to Stdout.
	Logf func(format string, args ...any)
	// Now is the clock seam; nil uses time.Now.
	Now func() time.Time
}

// Event describes one run.
type Event struct {
	// Paths are the last few changed files, relative to the root. Only for logs and for
	// the command's environment: the decision itself needs nothing but At.
	Paths []string
	// At is when the last change was seen (the start, for the first run).
	At time.Time
	// Startup marks the first run of a watcher, which Installs what is already on disk
	// rather than reacting to an edit.
	Startup bool
}

// Runner is the thing being watched for: it must return by the time ctx is done, and an
// error is reported and then forgotten so one bad build cannot stop the watcher.
type Runner func(ctx context.Context, ev Event) error

// DefaultSkipDirs are the directory names pruned at any depth: the repository's own
// metadata and the trees that hold dependencies or build output.
var DefaultSkipDirs = []string{".git", "node_modules", "vendor", "dist", "tmp", "external"}

// Run watches, debounces and runs until ctx is done. It runs once at startup and then
// whenever the tree has been quiet after a change. It returns nil on cancellation and only
// fails when it cannot watch at all (an unwatchable root, a nil runner).
func Run(ctx context.Context, opts Options, run Runner) error {
	if strings.TrimSpace(opts.Root) == "" {
		return errors.New("watch: Root is required")
	}
	if run == nil {
		return errors.New("watch: runner is required")
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	logf, warnf := loggers(opts)

	src, err := newSource(ctx, opts, warnf)
	if err != nil {
		return fmt.Errorf("watch %s: %w", opts.Root, err)
	}
	defer src.Close()
	files, dirs := src.Stats()
	logf("watching %d files, %d dirs under %s (quiet %s)", files, dirs, opts.Root, opts.Quiet)

	gate := &Gate{Quiet: opts.Quiet}
	// The tree as it is on disk now is the first thing to run for: a merge, a pull or a
	// checkout changes files while nothing is watching, and waiting for the next edit would
	// leave the installed binary stale. Seeding the gate makes that first run follow exactly
	// the same path as a change, quiet window included.
	startup := true
	gate.Changed(now())

	var timer *time.Timer
	var timerC <-chan time.Time
	stopTimer := func() {
		if timer == nil {
			return
		}
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		timer, timerC = nil, nil
	}
	defer stopTimer()
	schedule := func(d time.Duration) {
		stopTimer()
		if d <= 0 {
			return
		}
		timer = time.NewTimer(d)
		timerC = timer.C
	}

	// The changes one run is told about. Nothing here is a diff: these are the notification
	// paths, kept for the log and for the command's display.
	var pendingPaths []string
	seenPath := map[string]bool{}
	var loggedAt time.Time

	for {
		stamp := now()
		due, wait := gate.Due(stamp)
		if !due {
			// The wait is armed before blocking: with no event to wake the loop, the quiet
			// window is the only thing that can start the startup run.
			if wait > 0 {
				// One line per waiting window, not one per notification.
				if next := stamp.Add(wait); loggedAt.IsZero() || next.Sub(loggedAt) > time.Second || loggedAt.Sub(next) > time.Second {
					logf("waiting: next run in %s", round(wait))
					loggedAt = next
				}
				schedule(wait)
			}
			select {
			case <-ctx.Done():
				return nil
			case <-src.Changed():
				ev := src.Drain()
				gate.Changed(ev.At)
				startup = false
				// One line per new path: a directory and a file often report the same write.
				fresh := 0
				for _, path := range ev.Paths {
					if !seenPath[path] {
						seenPath[path] = true
						pendingPaths = append(pendingPaths, path)
						fresh++
					}
				}
				if fresh > 0 {
					logf("change: %s", summarize(pendingPaths))
				}
			case <-timerC:
				timer, timerC = nil, nil
			}
			continue
		}

		_, lastChange := gate.Pending()
		event := Event{Paths: sorted(pendingPaths), At: lastChange, Startup: startup}
		pendingPaths, seenPath = nil, map[string]bool{}
		loggedAt = time.Time{}

		started := now()
		if event.Startup {
			logf("run: start (startup)")
		} else {
			logf("run: start (%d changes)", len(event.Paths))
		}
		runErr := run(ctx, event)
		ended := now()
		gate.Ran()
		startup = false
		if ctx.Err() != nil {
			return nil
		}
		if runErr != nil {
			warnf("run failed after %s: %v", round(ended.Sub(started)), runErr)
			continue
		}
		logf("run: ok in %s", round(ended.Sub(started)))
	}
}

// loggers resolves the two output channels once, so every line has one home.
func loggers(opts Options) (logf, warnf func(format string, args ...any)) {
	out := opts.Stdout
	if out == nil {
		out = os.Stdout
	}
	errOut := opts.Stderr
	if errOut == nil {
		errOut = os.Stderr
	}
	logf = opts.Logf
	if logf == nil {
		logf = func(format string, args ...any) { fmt.Fprintf(out, format+"\n", args...) }
	}
	warnf = func(format string, args ...any) {
		fmt.Fprintf(errOut, "warning: "+format+"\n", args...)
	}
	return logf, warnf
}

// summarize names the first few paths and counts the rest, so a 200-file save does not
// scroll the decision off the screen.
func summarize(paths []string) string {
	const max = 3
	shown := paths
	if len(shown) > max {
		shown = shown[:max]
	}
	text := strings.Join(shown, ", ")
	if rest := len(paths) - len(shown); rest > 0 {
		text += fmt.Sprintf(" (+%d more)", rest)
	}
	return text
}

func round(d time.Duration) time.Duration {
	if d < time.Second {
		return d.Round(100 * time.Millisecond)
	}
	return d.Round(time.Second)
}

func sorted(paths []string) []string {
	out := append([]string(nil), paths...)
	sort.Strings(out)
	return out
}
