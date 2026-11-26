# Scenario

**Feature**: MainOnlyHook resolves the REVISION.txt conflict

```
base(+resolver) -> feature rewrites REVISION.txt -> main rewrites it
                -> linked worktree on feature -> Run({"rebase","main"})
```

## Steps

1. Set `req.Fixture = MainOnlyHook` and call `buildDiverged`, which commits the
   resolver form on the base commit.
2. `Run` rebases the worktree onto `main`; the resolver is expected to clear the
   `REVISION.txt` conflict and the driver to continue the rebase.

## Context

- The resolver sits in the main checkout working tree and is never committed, so the worktree has to fall back to it.

```go
import (
	"testing"

	"github.com/xhd2015/doctest/session"
)

func Setup(t *testing.T, d *session.Doctest, req *Request) error {
	t.Helper()
	req.Fixture = MainOnlyHook
	buildDiverged(t, req)
	return nil
}
```
