# Scenario

**Feature**: GoHook resolves the REVISION.txt conflict

```
base(+resolver) -> feature rewrites REVISION.txt -> main rewrites it
                -> linked worktree on feature -> Run({"rebase","main"})
```

## Steps

1. Set `req.Fixture = GoHook` and call `buildDiverged`, which commits the
   resolver form on the base commit.
2. `Run` rebases the worktree onto `main`; the resolver is expected to clear the
   `REVISION.txt` conflict and the driver to continue the rebase.

## Context

- The base commit carries `on-conflict/main.go`; the driver builds it and runs the binary with `on-conflict/` as cwd.

```go
import (
	"testing"

	"github.com/xhd2015/doctest/session"
)

func Setup(t *testing.T, d *session.Doctest, req *Request) error {
	t.Helper()
	req.Fixture = GoHook
	buildDiverged(t, req)
	return nil
}
```
