# Merge-back: sync main onto upstream before land

## Version
0.0.2

Before landing a linked worktree into main, `worktree.MergeBack` refreshes
**main** from its upstream (`git fetch`, then a replay onto the upstream tip
only when main is behind or diverged).

The replay is a **try**. It is attempted the same way a diverged worktree is
rebased, and it is aborted on conflict, so main keeps its commits and its tree.
Main that is level with, or ahead of, a stale upstream tracking ref is left
completely alone: an unconditional replay there flattens every local commit and
drops merges, which is exactly the incident this version fixes.

Upstream resolution:

1. Configured `branch.<name>.remote` + `branch.<name>.merge` when set
2. Else `origin/<current-branch>` when the `origin` remote exists
3. Else **skip** remote sync (local fixtures / no remote)

When a remote is resolved **and** the worktree is not already included in local
main: main must be clean; fetch/rebase failures are fatal (no land). When the
worktree HEAD is already in local main (same/ancestor), remote sync is skipped
(remove/noop; dirty main is allowed). Dry-run lists the same fetch/replay
commands without mutating main or the feature worktree.

# DSN (Domain Specific Notion)

**Participants**

- **Main** — named-branch checkout that receives the land
- **Upstream** — remote-tracking tip main rebases onto (`@{u}` or `origin/<branch>`)
- **Worktree** — linked branch being merged back
- **Remote sync** — pre-land `git fetch` on main, plus an optional replay of main
- **Try** — a replay whose conflict aborts it, leaving the checkout untouched

**Behaviors**

- When no remote can be resolved, remote sync is skipped and land proceeds as before.
- When the worktree HEAD is already included in local main, remote sync is skipped even if a remote exists (dirty main allowed).
- When a remote is resolved and the worktree is not included, main must be clean; fetch/rebase failures abort before land.
- Main level with, or ahead of, its upstream is never replayed: only the fetch runs.
- Main behind its upstream is replayed; that replay is a pure fast-forward.
- Main diverged from its upstream is replayed as a try; a conflict aborts it and main is unchanged.
- A failed replay aborts any rebase still in progress, so no checkout is left parked mid-replay.
- Dry-run lists the sync commands without replaying main or touching the feature worktree.

## Decision Tree

```
merge-back-main-sync
├── no-remote/                    no origin → sync skipped
│   └── ahead-ok/                 ahead land still succeeds
├── main-ahead/                   origin present but behind main
│   └── stale-origin-not-rewritten/  main's own range (with a merge) keeps its hashes
└── with-remote/                  origin present
    ├── behind-success/           main behind origin → sync then rebased-and-merged
    ├── dirty-main-errors/        dirty main + ahead → error, no land
    ├── diverged-conflict-aborts/ main diverged + conflicting edit → abort, main unchanged
    ├── included-dirty-main-ok/   included + dirty main + Remove → removed
    ├── included-dirty-main-dry-run/  included + dirty main + DryRun+Remove → remove-only plan
    ├── missing-remote-branch-errors/  origin exists but branch missing → error
    └── dry-run-lists-sync/       DryRun prints fetch + rebase
```

## Test Index

| Leaf | Outcome |
|------|---------|
| `no-remote/ahead-ok` | No origin: MergeBack lands ahead branch (Action=merged) |
| `main-ahead/stale-origin-not-rewritten` | Origin behind main (range contains a merge): main's pre-land tip stays an ancestor, the merge survives, land succeeds |
| `with-remote/behind-success` | Main behind origin: sync then land as `rebased-and-merged`; main has remote-only + feature |
| `with-remote/dirty-main-errors` | Dirty main + ahead → error containing `main-sync` |
| `with-remote/diverged-conflict-aborts` | Main diverged + same-line edit → error containing `main-sync`; main SHA and the contested file unchanged; no rebase in progress; feature not landed |
| `with-remote/included-dirty-main-ok` | Included + dirty main + Remove → Action=removed; no origin rebase |
| `with-remote/included-dirty-main-dry-run` | Included + dirty main + DryRun+Remove → remove-only plan (no fetch/rebase) |
| `with-remote/missing-remote-branch-errors` | Fetch of missing branch → error |
| `with-remote/dry-run-lists-sync` | DryRun stdout contains `fetch` and `rebase origin/` |

## How to Run

```sh
doctest vet ./git/worktree/tests/merge-back-main-sync
doctest test ./git/worktree/tests/merge-back-main-sync
```

```go
import (
	"bytes"
	"path/filepath"
	"testing"
	"time"

	"github.com/xhd2015/doctest/session"
	"github.com/xhd2015/dot-pkgs/go-pkgs/git/worktree"
)

type Request struct {
	WorkRoot   string
	MainRepo   string
	SourcePath string
	DryRun     bool
	Remove     bool
	// RequiredFetch asks for a fatal fetch failure, as --fetch does on a CLI.
	RequiredFetch bool
	// FetchTimeout overrides the fetch budget. Zero keeps the package default.
	FetchTimeout time.Duration
	Stdout        *bytes.Buffer
	Stderr        *bytes.Buffer
}

type Response struct {
	Action string
	Err    string
	// Elapsed is how long MergeBack took. A bounded fetch must return near its
	// budget instead of waiting for the remote to give up on its own.
	Elapsed time.Duration
}

func Run(t *testing.T, d *session.Doctest, req *Request) (*Response, error) {
	opts := worktree.MergeBackOptions{
		SourcePath: req.SourcePath,
		DryRun:     req.DryRun,
		Remove:     req.Remove,
		TmpDir:     filepath.Join(req.WorkRoot, ".wrk", "worktrees"),
		Confirm: func(plan worktree.MergeBackPlan) (bool, error) {
			return true, nil
		},
	}
	if req.RequiredFetch {
		opts.FetchFailure = worktree.FetchFail
	}
	opts.FetchTimeout = req.FetchTimeout
	if req.Stdout != nil {
		opts.Stdout = req.Stdout
	}
	if req.Stderr != nil {
		opts.Stderr = req.Stderr
	}
	started := time.Now()
	result, err := worktree.MergeBack(opts)
	elapsed := time.Since(started)
	if err != nil {
		return &Response{Err: err.Error(), Elapsed: elapsed}, nil
	}
	if result == nil {
		return &Response{Elapsed: elapsed}, nil
	}
	return &Response{Action: result.Action, Elapsed: elapsed}, nil
}
```
