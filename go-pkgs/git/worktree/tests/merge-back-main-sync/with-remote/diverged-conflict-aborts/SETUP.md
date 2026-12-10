# Scenario

**Feature**: a main that cannot be replayed is aborted, not left half-rebased

```
main and origin both moved, and they edit the same file
  -> MergeBack tries the main-sync replay
  -> it conflicts -> abort
  -> main keeps its commits and its tree; the land does not happen
```

The pre-land replay of main is a *try*, exactly like the replay of a diverged
worktree: a conflict aborts it, so main is bit-for-bit what it was. Only a
replay that applies is allowed to move main.

Builds on the `with-remote` fixture (main pushed, `origin` bare, `feature`
worktree ahead of main and not yet included, so the sync really runs).

```go
import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/xhd2015/doctest/session"
)

func Setup(t *testing.T, d *session.Doctest, req *Request) error {
	// Main edits shared.txt...
	shared := filepath.Join(req.MainRepo, "shared.txt")
	if err := os.WriteFile(shared, []byte("main\n"), 0644); err != nil {
		return err
	}
	runGit(t, req.MainRepo, "add", "shared.txt")
	runGit(t, req.MainRepo, "commit", "-m", "main edits shared")

	// ...and origin edits the same line, so a replay must conflict.
	other := filepath.Join(req.WorkRoot, "other-conflict")
	runGit(t, req.WorkRoot, "clone", filepath.Join(req.WorkRoot, "bare.git"), other)
	runGit(t, other, "config", "user.email", "test@test.com")
	runGit(t, other, "config", "user.name", "Test")
	if err := os.WriteFile(filepath.Join(other, "shared.txt"), []byte("origin\n"), 0644); err != nil {
		return err
	}
	runGit(t, other, "add", "shared.txt")
	runGit(t, other, "commit", "-m", "origin edits shared")
	runGit(t, other, "push", "origin", "master")

	// Record main's identity so the assert can prove it did not move.
	for name, args := range map[string][]string{
		"main-before.txt":   {"rev-parse", "HEAD"},
		"shared-before.txt": {"show", "HEAD:shared.txt"},
	} {
		val := runGitOutput(t, req.MainRepo, args...)
		if err := os.WriteFile(filepath.Join(req.WorkRoot, name), []byte(fmt.Sprintf("%s\n", val)), 0644); err != nil {
			return err
		}
	}
	return nil
}
```
