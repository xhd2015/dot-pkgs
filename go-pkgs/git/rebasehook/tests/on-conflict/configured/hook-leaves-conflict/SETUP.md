# Scenario

**Feature**: NoopHook resolves the REVISION.txt conflict

```
base(+resolver) -> feature rewrites REVISION.txt -> main rewrites it
                -> linked worktree on feature -> Run({"rebase","main"})
```

## Steps

1. Set `req.Fixture = NoopHook` and call `buildDiverged`, which commits the
   resolver form on the base commit.
2. `Run` rebases the worktree onto `main`; the resolver is expected to clear the
   `REVISION.txt` conflict and the driver to continue the rebase.

## Context

- The resolver exits 0 without staging anything — the case that proves exit status alone is not evidence.

```go
import (
	"testing"

	"github.com/xhd2015/doctest/session"
)

func Setup(t *testing.T, d *session.Doctest, req *Request) error {
	t.Helper()
	req.Fixture = NoopHook
	buildDiverged(t, req)
	return nil
}
```
