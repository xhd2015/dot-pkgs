# Rebase on-conflict hook — discovery and driver

Proves that `rebasehook.Run` resolves rebase conflicts with a resolver the
repository commits, and that a repository without one behaves exactly like a
plain `git rebase`.

Import path under test:

`github.com/xhd2015/dot-pkgs/go-pkgs/git/rebasehook`

# DSN (Domain Specific Notion)

**Participants**

- **Driver** — `rebasehook.Run`: runs `git rebase`, detects a conflicted stop,
  invokes the resolver, re-checks the unmerged set, then continues the rebase.
- **Repository settings** — the resolver committed under
  `script/git/hooks/rebase/on-conflict` (`on-conflict.sh`, `on-conflict/run.sh`,
  or a Go `package main` in `on-conflict/`). Presence is the whole configuration.
- **Resolver** — runs with its own directory as the working directory; it finds
  the repository root with `git rev-parse --show-toplevel`.
- **Unmerged set** — `git diff --diff-filter=U`: what the resolver still leaves
  to the operator.

**Behaviors**

- No resolver: a conflicted stop returns `ErrConflict` and leaves the rebase
  exactly where git left it. No mutation, no implicit abort.
- Resolver clears the unmerged set: the driver runs `git rebase --continue` and,
  when the rebase finishes, reports `Finished` with the count it resolved.
- Resolver leaves any unmerged path: the driver stops with `ErrConflict` and
  never continues, so a half-resolved rebase is not committed.
- Resolver exits non-zero: `ErrHookFailed`; the rebase stays as the resolver
  left it.
- A stop without conflicts (interactive `break`/`edit`, which exits 0 with the
  rebase still in progress) is `Paused`: the resolver is not consulted.
- `--abort`/`--skip`/`--quit` never consult the resolver.
- Discovery order is `on-conflict.sh`, then `on-conflict/run.sh`, then a Go
  `package main` under `on-conflict/`; a directory of Go files without
  `package main` is not a resolver.
- A linked worktree that does not carry the resolver falls back to the main
  checkout: the setting belongs to the repository, not to one commit.

## Version

0.0.1

## Decision Tree

```
on-conflict
├── configured/
│   ├── shell-resolves/          (LEAF) on-conflict.sh clears the conflict
│   ├── run-sh-resolves/         (LEAF) on-conflict/run.sh clears it
│   ├── go-resolves/             (LEAF) package main under on-conflict/
│   ├── shell-wins/              (LEAF) all three forms: shell runs, others do not
│   ├── go-not-main/             (LEAF) helper package is not a resolver
│   ├── hook-fails/              (LEAF) exit 1 → ErrHookFailed
│   ├── hook-leaves-conflict/    (LEAF) partial resolve → ErrConflict, no continue
│   ├── worktree-falls-back/     (LEAF) resolver only in main checkout
│   └── multi-commit/            (LEAF) two conflicted commits, one resolver run each
└── unconfigured/
    ├── conflict-untouched/      (LEAF) ErrConflict, rebase still paused
    └── break-pauses/            (LEAF) interactive break → Paused, hook not consulted
```

## Test Index

| # | Leaf | Description |
|---|------|-------------|
| 1 | `configured/shell-resolves` | `on-conflict.sh` resolves; rebound commit lands on the new base |
| 2 | `configured/run-sh-resolves` | `on-conflict/run.sh` is the resolver; cwd is `on-conflict/` |
| 3 | `configured/go-resolves` | Go `package main` is built and run with cwd `on-conflict/` |
| 4 | `configured/shell-wins` | All three present; only the shell resolver's marker exists |
| 5 | `configured/go-not-main` | `package helper` → no resolver, plain conflict error |
| 6 | `configured/hook-fails` | Exit 1 → `ErrHookFailed`, rebase still in progress |
| 7 | `configured/hook-leaves-conflict` | Resolver no-ops → `ErrConflict`, rebase not continued |
| 8 | `configured/worktree-falls-back` | Hook only on main; the linked worktree still resolves |
| 9 | `configured/multi-commit` | Two conflicts → two resolver rounds, `Resolved=2` |
| 10 | `unconfigured/conflict-untouched` | No resolver: `ErrConflict`, unmerged path preserved |
| 11 | `unconfigured/break-pauses` | Interactive break: `Paused`, no hook run |

## How to Run

```sh
cd external/dot-pkgs-master-2026-11-30/go-pkgs
doctest vet ./git/rebasehook/tests/on-conflict
doctest test ./git/rebasehook/tests/on-conflict/...
```

```go
import (
	"bytes"
	"errors"
	"testing"

	"github.com/xhd2015/doctest/session"
	"github.com/xhd2015/dot-pkgs/go-pkgs/git/rebasehook"
)

// Fixture selects the resolver a leaf commits, if any.
type Fixture string

const (
	NoHook         Fixture = ""
	ShellHook      Fixture = "shell"
	RunShHook      Fixture = "run-sh"
	GoHook         Fixture = "go"
	AllHooks       Fixture = "all"
	GoNotMain      Fixture = "go-not-main"
	FailingHook    Fixture = "fail"
	NoopHook       Fixture = "noop"
	MainOnlyHook   Fixture = "main-only"
	MultiCommit    Fixture = "multi-commit"
	// LaterHook puts the resolver in a commit the rebase replays *after* the
	// conflicting one, which is the shape a repository has when the resolver
	// was added on top of the work being rebased.
	LaterHook Fixture = "later-hook"
)

// Request drives one rebasehook.Run call.
type Request struct {
	WorkRoot string
	// Repo is the checkout the rebase runs in.
	Repo string
	// MainRepo is the main checkout (equal to Repo unless the leaf rebases in
	// a linked worktree).
	MainRepo string
	// Fixture is the resolver committed for this leaf.
	Fixture Fixture
	// Args is the rebase invocation; the root fixture sets {"rebase", "main"}.
	Args []string
	// Env is appended to the environment of git and the resolver; a leaf that
	// drives an interactive rebase points GIT_SEQUENCE_EDITOR with it.
	Env []string
	// MaxRounds overrides the driver default when non-zero.
	MaxRounds int
}

// Response is what the driver reported, plus the facts leaves assert on.
type Response struct {
	HookRan   bool
	Hook      string
	Rounds    int
	Resolved  int
	Finished  bool
	Paused    bool
	Conflicts []string
	// ErrClass is "", "conflict", "hook-failed" or "other".
	ErrClass string
	Output   string
}

func Run(t *testing.T, d *session.Doctest, req *Request) (*Response, error) {
	resp := &Response{}
	var stdout, stderr bytes.Buffer
	out, err := rebasehook.Run(t.Context(), rebasehook.Options{
		Dir:       req.Repo,
		Args:      req.Args,
		Env:       append(isolatedGitEnv(), req.Env...),
		Stdout:    &stdout,
		Stderr:    &stderr,
		MaxRounds: req.MaxRounds,
	})
	resp.HookRan = out.HookRan
	resp.Hook = out.Hook
	resp.Rounds = out.Rounds
	resp.Resolved = out.Resolved
	resp.Finished = out.Finished
	resp.Paused = out.Paused
	resp.Conflicts = out.Conflicts
	resp.Output = stdout.String() + stderr.String() + out.Output
	switch {
	case err == nil:
		resp.ErrClass = ""
	case errors.Is(err, rebasehook.ErrConflict):
		resp.ErrClass = "conflict"
	case errors.Is(err, rebasehook.ErrHookFailed):
		resp.ErrClass = "hook-failed"
	default:
		resp.ErrClass = "other"
	}
	return resp, err
}
```
