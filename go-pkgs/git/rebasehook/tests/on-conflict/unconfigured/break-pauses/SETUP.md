# Scenario

**Feature**: an interactive rebase that stops at `break` is `Paused`, not a conflict

```
base(+on-conflict.sh) -> feature commit -> rebase -i with a break after the pick
```

## Steps

1. Build the diverged pair with `ShellHook` installed anyway: the leaf proves a
   resolver is not consulted for a stop that has no conflicts.
2. Write a sequence editor that inserts `break` after the first pick and point
   `req.Env` at it.
3. Run `rebase -i --onto main HEAD~1`, which stops at the break with exit 0.

## Context

- Git exits 0 for a rebase that stops at `break` while `rebase-merge` remains.
  Exit status alone is therefore not evidence that the rebase finished; the
  driver asks the repository state instead.

```go
import (
	"os"
	"path/filepath"
	"testing"

	"github.com/xhd2015/doctest/session"
)

func Setup(t *testing.T, d *session.Doctest, req *Request) error {
	t.Helper()
	// A repository whose rebase stops at `break` without any conflict: the two
	// sides touch different files, so a resolver would have nothing to do.
	repo := filepath.Join(req.WorkRoot, "break-repo")
	if err := os.MkdirAll(repo, 0755); err != nil {
		return err
	}
	git(t, repo, "init", "-b", "main")
	git(t, repo, "config", "user.email", "test@test.com")
	git(t, repo, "config", "user.name", "Test")
	writeFile(t, filepath.Join(repo, "REVISION.txt"), "base", 0644)
	writeResolver(t, repo, ShellHook)
	git(t, repo, "add", "-A")
	git(t, repo, "commit", "-m", "base")

	git(t, repo, "checkout", "-b", "feature")
	writeFile(t, filepath.Join(repo, "feature.txt"), "feature\n", 0644)
	git(t, repo, "add", "-A")
	git(t, repo, "commit", "-m", "feature")

	git(t, repo, "checkout", "main")
	writeFile(t, filepath.Join(repo, "main.txt"), "main\n", 0644)
	git(t, repo, "add", "-A")
	git(t, repo, "commit", "-m", "main")

	git(t, repo, "checkout", "feature")
	editor := filepath.Join(req.WorkRoot, "seq-editor.sh")
	script := "#!/usr/bin/env bash\nawk 'NR==1{print; print \"break\"; next} {print}' \"$1\" > \"$1.new\" && mv \"$1.new\" \"$1\"\n"
	if err := os.WriteFile(editor, []byte(script), 0755); err != nil {
		return err
	}
	req.Repo = repo
	req.MainRepo = repo
	req.Args = []string{"rebase", "-i", "--onto", "main", "HEAD~1"}
	req.Env = []string{"GIT_SEQUENCE_EDITOR=" + editor}
	return nil
}
```
