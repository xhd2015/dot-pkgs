package rebasehook

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// ErrConflict reports a rebase that stopped on unmerged paths which the
// repository's on-conflict resolver did not clear. Callers keep their own stop
// semantics: wrk aborts the rebase and fails the land, eluc leaves the rebase
// paused for the operator.
var ErrConflict = errors.New("rebase conflict")

// ErrHookFailed reports a resolver that could not run, or that ran and exited
// non-zero. The rebase is left exactly as the resolver left it.
var ErrHookFailed = errors.New("on-conflict hook failed")

// DefaultMaxRounds bounds resolver invocations for a single rebase. A rebase
// replays one commit per conflict stop, so the cap is generous; it exists only
// so a resolver that never finishes cannot spin forever.
const DefaultMaxRounds = 10

// Options configures Run.
type Options struct {
	// Dir is the checkout to rebase in.
	Dir string
	// Args is the rebase invocation, e.g. {"rebase", "origin/main"} or
	// {"rebase", "--continue"}. Args[0] must be "rebase".
	Args []string
	// Env is appended to the inherited environment for git and the resolver.
	// A caller that needs GIT_SEQUENCE_EDITOR for an interactive rebase passes
	// it here; it survives the resolver round-trips.
	Env []string
	// Stdout and Stderr receive git and resolver output as it happens.
	Stdout io.Writer
	Stderr io.Writer
	// MaxRounds overrides DefaultMaxRounds.
	MaxRounds int
}

// Outcome reports what Run did.
type Outcome struct {
	// HookRan is true when a configured resolver was executed at least once.
	HookRan bool
	// Hook is the resolver description for log lines.
	Hook string
	// Rounds is how many times the resolver ran.
	Rounds int
	// Resolved is how many unmerged paths the resolver cleared.
	Resolved int
	// Finished is true when the rebase completed (or was already complete).
	Finished bool
	// Paused is true when the rebase stopped without conflicts — an
	// interactive `break`, `edit`, or a resolver that left the rebase to the
	// operator. The rebase is still in progress.
	Paused bool
	// Conflicts lists unmerged paths when the rebase stopped unresolved.
	Conflicts []string
	// Output is everything git and the resolver wrote, for error reporting.
	Output string
}

// Run executes a rebase and, when it stops on conflicts, runs the repository's
// configured on-conflict resolver and continues the rebase.
//
// Without a resolver the function is a plain `git rebase` wrapper: it returns
// ErrConflict for a conflicted stop and leaves the rebase untouched, so callers
// keep their previous behaviour.
func Run(ctx context.Context, opts Options) (Outcome, error) {
	out := Outcome{}
	if strings.TrimSpace(opts.Dir) == "" {
		return out, fmt.Errorf("rebasehook: Run requires Dir")
	}
	args := opts.Args
	if len(args) == 0 {
		return out, fmt.Errorf("rebasehook: Run requires rebase args")
	}
	// Callers pass per-invocation git options in front of the subcommand
	// (`-c rebase.backend=merge rebase --onto ...`), so the subcommand is located
	// rather than assumed to be first.
	subIdx := indexOf(args, "rebase")
	if subIdx < 0 {
		return out, fmt.Errorf("rebasehook: Run requires a rebase invocation, got git %s", strings.Join(args, " "))
	}

	log := newTeeLog(opts.Stdout, opts.Stderr)
	defer func() { out.Output = log.String() }()

	// A resolver is relevant only for a rebase that continues; abort/skip/quit
	// and a plain successful rebase never need it.
	rebaseArgs := args[subIdx+1:]
	resolveConflicts := !hasFlag(rebaseArgs, "--abort") && !hasFlag(rebaseArgs, "--skip") && !hasFlag(rebaseArgs, "--quit")

	hook, err := Resolve(opts.Dir)
	if err != nil {
		// Discovery is a convenience, not a precondition: when the repository
		// state cannot be read, let git itself report the failure instead of
		// replacing its message with a discovery error.
		hook = nil
	}
	if hook != nil {
		out.Hook = hook.String()
		// Pin the resolver while the tree is still the one the rebase starts
		// from: replaying a commit that predates the resolver deletes it.
		release := hook.Prepare(ctx, log.stdout, log.stderr)
		defer release()
	}

	env := mergeEnv(os.Environ(), opts.Env, []string{
		"GIT_EDITOR=true",
		"GIT_SEQUENCE_EDITOR=true",
		"GIT_TERMINAL_PROMPT=0",
	})

	runErr := runGit(ctx, opts.Dir, env, args, log)
	if !InProgress(opts.Dir) {
		// The exit status is not the question: `git rebase -i` stops at a
		// `break` with status 0, and a rebase that genuinely failed still ends
		// with no state left to continue from.
		if runErr != nil {
			return out, runErr
		}
		out.Finished = true
		return out, nil
	}
	if !resolveConflicts {
		out.Conflicts, _ = UnmergedPaths(opts.Dir)
		return out, runErr
	}

	rounds := 0
	maxRounds := opts.MaxRounds
	if maxRounds <= 0 {
		maxRounds = DefaultMaxRounds
	}
	conflicts, _ := UnmergedPaths(opts.Dir)
	// continues counts `git rebase --continue` invocations, so a continue that
	// keeps failing without leaving a conflict cannot spin forever.
	continues := 0
	for {
		if len(conflicts) == 0 {
			// No unmerged paths, but the rebase is still stopped. Two very
			// different things look like this:
			//
			//   - an operator stop — `break` or `edit` in an interactive rebase —
			//     which must be left exactly where the operator put it; and
			//   - a stop whose conflict git already resolved and staged itself,
			//     because rerere recognised it and rerere.autoupdate is on.
			//     Nothing is unmerged there, yet the replayed commit is still not
			//     created, so the branch is half replayed.
			//
			// The rebase's own todo says which one this is; continuing the second
			// is what finishes it, and leaving it paused fails the land.
			if !stoppedOnUnfinishedCommit(InProgressDir(opts.Dir)) {
				out.Paused = true
				return out, nil
			}
			if continues >= maxRounds {
				out.Paused = true
				return out, fmt.Errorf("%w: rebase stayed stopped after %d continue attempt(s)", ErrConflict, continues)
			}
			continues++
			done, err := rebaseContinue(ctx, opts.Dir, env, log)
			if err != nil {
				return out, err
			}
			if done {
				out.Finished = true
				return out, nil
			}
			if conflicts, err = UnmergedPaths(opts.Dir); err != nil {
				return out, err
			}
			continue
		}
		if hook == nil {
			out.Conflicts = conflicts
			return out, fmt.Errorf("%w: %d unmerged path(s) remain and no %s resolver is configured", ErrConflict, len(conflicts), HookPath)
		}
		if rounds >= maxRounds {
			out.Conflicts = conflicts
			return out, fmt.Errorf("%w: %s ran %d time(s) and %d unmerged path(s) remain", ErrConflict, hook.String(), rounds, len(conflicts))
		}
		rounds++
		out.HookRan = true
		out.Rounds = rounds
		if err := hook.Run(ctx, log.stdout, log.stderr); err != nil {
			out.Conflicts = conflicts
			return out, fmt.Errorf("%w: %w", ErrHookFailed, err)
		}
		remaining, err := UnmergedPaths(opts.Dir)
		if err != nil {
			return out, err
		}
		if len(remaining) > 0 {
			out.Conflicts = remaining
			return out, fmt.Errorf("%w: %s left %d unmerged path(s): %s", ErrConflict, hook.String(), len(remaining), strings.Join(remaining, ", "))
		}
		out.Resolved += len(conflicts)

		// Conflicts are staged; finish the commit the rebase is replaying.
		continues++
		done, err := rebaseContinue(ctx, opts.Dir, env, log)
		if err != nil {
			return out, err
		}
		if done {
			out.Finished = true
			return out, nil
		}
		// The next commit may conflict as well: go round again.
		if conflicts, err = UnmergedPaths(opts.Dir); err != nil {
			return out, err
		}
	}
}

// rebaseContinue runs `git rebase --continue` and reports whether the rebase is
// over. A non-zero exit while the rebase is still in progress is not a failure
// of its own: the commit being replayed may have conflicted again, which the
// caller reads from the unmerged set. An exit that did end the rebase is
// returned as an error, because that is a rebase that stopped badly.
func rebaseContinue(ctx context.Context, dir string, env []string, log *teeLog) (done bool, err error) {
	runErr := runGit(ctx, dir, env, []string{"rebase", "--continue"}, log)
	if !InProgress(dir) {
		return true, runErr
	}
	return false, nil
}

// InProgressDir returns the git directory holding the rebase state, or "" when
// no rebase is in progress.
func InProgressDir(dir string) string {
	gitDir, err := GitDir(dir)
	if err != nil {
		return ""
	}
	for _, name := range []string{"rebase-merge", "rebase-apply"} {
		path := filepath.Join(gitDir, name)
		if info, statErr := os.Stat(path); statErr == nil && info.IsDir() {
			return path
		}
	}
	return ""
}

// stoppedOnUnfinishedCommit reports whether a stopped rebase is stopped *on* a
// commit it has not finished creating, as opposed to at an operator stop.
//
// `git rebase -i` records what it just did in rebase-merge/done: an unfinished
// replay ends in a `pick` line (git stops because creating that commit failed or
// because a resolver left it staged), while an ask-the-operator stop ends in the
// verb the operator wrote, `break` or `edit`. A `merge`/`reword` stop that rewrote
// history is likewise the operator's, so only `pick` counts.
func stoppedOnUnfinishedCommit(rebaseDir string) bool {
	if rebaseDir == "" {
		return false
	}
	raw, err := os.ReadFile(filepath.Join(rebaseDir, "done"))
	if err != nil {
		// A non-interactive rebase has no done file; a stop without conflicts and
		// without a todo is the ambiguous case, which the caller keeps as Paused.
		return false
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		fields := strings.Fields(lines[i])
		if len(fields) == 0 || strings.HasPrefix(fields[0], "#") {
			continue
		}
		return fields[0] == "pick"
	}
	return false
}

// InProgress reports whether dir has a rebase in progress. The probe asks Git
// for the git directory because in a linked worktree ".git" is a file that
// points elsewhere; the rebase state lives in that other directory.
func InProgress(dir string) bool {
	gitDir, err := GitDir(dir)
	if err != nil {
		return false
	}
	for _, name := range []string{"rebase-merge", "rebase-apply"} {
		if _, err := os.Stat(filepath.Join(gitDir, name)); err == nil {
			return true
		}
	}
	return false
}

// GitDir returns the absolute git directory of the checkout in dir.
func GitDir(dir string) (string, error) {
	out, err := gitText(dir, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return "", err
	}
	path := strings.TrimSpace(out)
	if path == "" {
		return "", fmt.Errorf("empty git directory for %s", dir)
	}
	return path, nil
}

// UnmergedPaths lists the repository-relative paths with unresolved conflicts.
func UnmergedPaths(dir string) ([]string, error) {
	out, err := gitText(dir, "diff", "--name-only", "-z", "--diff-filter=U")
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, path := range strings.Split(out, "\x00") {
		if path = strings.TrimSpace(path); path != "" {
			paths = append(paths, path)
		}
	}
	return paths, nil
}

// indexOf returns the position of want in args, or -1.
func indexOf(args []string, want string) int {
	for i, arg := range args {
		if arg == want {
			return i
		}
	}
	return -1
}

// hasFlag reports whether any rebase argument equals flag.
func hasFlag(args []string, flag string) bool {
	for _, arg := range args {
		if arg == flag {
			return true
		}
	}
	return false
}

// runGit runs one git command in dir with output forwarded to log.
func runGit(ctx context.Context, dir string, env []string, args []string, log *teeLog) error {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	cmd.Dir = dir
	cmd.Env = env
	cmd.Stdout = log.stdout
	cmd.Stderr = log.stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(log.String())
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("git %s: %w\n%s", strings.Join(args, " "), err, lastLines(msg, 8))
	}
	return nil
}

// mergeEnv layers overrides over base (later wins) and adds defaults only for
// keys the caller did not set.
func mergeEnv(base, overrides, defaults []string) []string {
	order := make([]string, 0, len(base)+len(overrides)+len(defaults))
	values := map[string]string{}
	set := func(entry string) {
		key, value, ok := strings.Cut(entry, "=")
		if !ok {
			return
		}
		if _, seen := values[key]; !seen {
			order = append(order, key)
		}
		values[key] = value
	}
	for _, entry := range base {
		set(entry)
	}
	for _, entry := range overrides {
		set(entry)
	}
	for _, entry := range defaults {
		key, _, _ := strings.Cut(entry, "=")
		if _, seen := values[key]; !seen {
			set(entry)
		}
	}
	merged := make([]string, 0, len(order))
	for _, key := range order {
		merged = append(merged, key+"="+values[key])
	}
	return merged
}

// teeLog forwards output to the caller's writers and keeps a bounded copy for
// error messages.
type teeLog struct {
	stdout, stderr io.Writer
	buf            bytes.Buffer
}

// newTeeLog wraps the caller's writers so every stdout/stderr byte is both
// forwarded live and appended to the error-message copy.
func newTeeLog(stdout, stderr io.Writer) *teeLog {
	log := &teeLog{}
	log.stdout = io.MultiWriter(writerOrDiscard(stdout), &log.buf)
	log.stderr = io.MultiWriter(writerOrDiscard(stderr), &log.buf)
	return log
}

func (l *teeLog) String() string { return l.buf.String() }

// lastLines keeps the tail of a git message for an error line.
func lastLines(text string, n int) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	if len(lines) <= n {
		return strings.Join(lines, "\n")
	}
	return strings.Join(lines[len(lines)-n:], "\n")
}
