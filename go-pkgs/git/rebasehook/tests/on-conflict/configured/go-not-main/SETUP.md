# Scenario

**Feature**: GoNotMain resolves the REVISION.txt conflict

```
base(+resolver) -> feature rewrites REVISION.txt -> main rewrites it
                -> linked worktree on feature -> Run({"rebase","main"})
```

## Steps

1. Set `req.Fixture = GoNotMain` and call `buildDiverged`, which commits the
   resolver form on the base commit.
2. `Run` rebases the worktree onto `main`; the resolver is expected to clear the
   `REVISION.txt` conflict and the driver to continue the rebase.

## Context

- `on-conflict/helper.go` declares `package helper`, so discovery finds no resolver and the branch must behave like the unconfigured one.

```go
import (
	"testing"

	"github.com/xhd2015/doctest/session"
)

func Setup(t *testing.T, d *session.Doctest, req *Request) error {
	t.Helper()
	req.Fixture = GoNotMain
	buildDiverged(t, req)
	return nil
}
```
