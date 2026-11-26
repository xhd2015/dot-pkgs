# Scenario

**Feature**: a repository that configures no resolver

```
# parent: diverged pair, no script/git/hooks/rebase/on-conflict*
Worktree(feature) -> Run(rebase ...) -> plain git semantics
```

## Steps

1. Leaves call `buildDiverged` with `Fixture = NoHook`, so nothing is installed.
2. Leaves run their rebase and assert the driver changed nothing.

## Context

- The point of this branch: adding the feature must not change the outcome for a
  repository that never opted in.

```go
import "testing"

func markerAlwaysAbsent(t *testing.T, req *Request) bool {
	t.Helper()
	for _, name := range []string{"shell", "run-sh", "go", "noop", "main-only"} {
		if markerExists(t, req.Repo, name) {
			return true
		}
	}
	return false
}
```
