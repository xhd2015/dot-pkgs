# Scenario

**Feature**: a conflicted rebase without a resolver keeps git's state

```
base(no resolver) -> feature rewrites REVISION.txt twice -> main also does
                  -> linked worktree -> Run({"rebase","main"}) -> ErrConflict
```

## Steps

1. Set `req.Fixture = NoHook` and call `buildDiverged`; nothing is installed.
2. `Run` must leave the conflict exactly as a bare `git rebase` would.

## Context

- The common case: most repositories have no resolver. `rebasehook.Run` must
  then be a transparent `git rebase` wrapper so callers keep the behaviour they
  had before this feature.

```go
import (
	"testing"

	"github.com/xhd2015/doctest/session"
)

func Setup(t *testing.T, d *session.Doctest, req *Request) error {
	t.Helper()
	req.Fixture = NoHook
	buildDiverged(t, req)
	return nil
}
```
