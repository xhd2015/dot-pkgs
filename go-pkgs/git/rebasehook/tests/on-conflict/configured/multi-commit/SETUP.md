# Scenario

**Feature**: two conflicted commits, one resolver run per stop

```
base(+on-conflict.sh) -> feature rewrites REVISION.txt twice -> main also does
                      -> linked worktree on feature -> Run({"rebase","main"})
```

## Steps

1. Set `req.Fixture = ShellHook` and build the diverged pair.
2. Add a second commit on the feature branch that rewrites `REVISION.txt` again,
   so the rebase stops twice.
3. `Run` resolves each stop and finishes the rebase.

## Context

- `Rounds` counts resolver invocations; `Resolved` counts the unmerged paths it
  cleared. Two stops therefore mean `Rounds=2` and `Resolved=2`.

```go
import (
	"path/filepath"
	"testing"

	"github.com/xhd2015/doctest/session"
)

func Setup(t *testing.T, d *session.Doctest, req *Request) error {
	t.Helper()
	req.Fixture = ShellHook
	buildDiverged(t, req)
	writeFile(t, filepath.Join(req.Repo, "REVISION.txt"), "feature-again", 0644)
	git(t, req.Repo, "add", "-A")
	git(t, req.Repo, "commit", "-m", "feature rewrites the stamp again")
	return nil
}
```
