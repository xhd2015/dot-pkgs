# Scenario

**Feature**: a resolver that lands after the conflicting commit still runs

```
# spl's real shape: the dependency bump conflicts, the resolver comes later
base -> dependency bump (rewrites REVISION.txt) -> add resolver (+ build it)
     -> main rewrites REVISION.txt -> worktree rebased onto main
```

## Steps

1. Set `req.Fixture = LaterHook` and call `buildDiverged`.
2. `buildDiverged` commits a stamp bump, then the Go resolver, so the resolver
   sits *above* the commit that conflicts.
3. `Run` rebases the worktree onto `main`.

## Context

- This is the case that failed a real land: a rebase checks out one commit at a
  time, so replaying the conflicting commit deletes the resolver directory from
  the working tree — the files are not in that commit. A driver that looks for
  the resolver when the conflict appears finds nothing.
- The resolver therefore has to be pinned before the rebase starts.

```go
import (
	"testing"

	"github.com/xhd2015/doctest/session"
)

func Setup(t *testing.T, d *session.Doctest, req *Request) error {
	t.Helper()
	req.Fixture = LaterHook
	buildDiverged(t, req)
	return nil
}
```
