# Scenario

**Feature**: main ahead of a stale origin keeps its own history

```
main gains its own commits + a merge of another branch, origin stays behind
feature worktree is NOT included in main
  -> MergeBack
  -> main's history is byte-identical before and after
```

This is the shape of the spl incident: local main carried an entire day of
commits plus a merge of an unrelated branch, `origin/master` still pointed at an
older tip, and the worktree being landed was not in main yet — so the
pre-land sync ran, and its unconditional `rebase` replayed the whole range.
Every commit got a new hash and the merge disappeared, while the files stayed
identical.

```go
import (
	"os"
	"path/filepath"

	"github.com/xhd2015/doctest/session"
)

func Setup(t *testing.T, d *session.Doctest, req *Request) error {
	// main + bare origin + feature worktree, origin level with main.
	mainRepo := filepath.Join(req.WorkRoot, "main")
	if err := os.MkdirAll(mainRepo, 0755); err != nil {
		return err
	}
	initRepo(t, mainRepo, "master")

	bare := filepath.Join(req.WorkRoot, "bare.git")
	runGit(t, req.WorkRoot, "clone", "--bare", mainRepo, bare)
	runGit(t, mainRepo, "remote", "add", "origin", bare)
	runGit(t, mainRepo, "push", "-u", "origin", "master")

	// The branch being landed branches off the pushed tip and stays unmerged,
	// so main cannot consider it included and the sync really runs.
	featureWT := filepath.Join(req.WorkRoot, "feature")
	addWorktree(t, mainRepo, featureWT, "feature")
	if err := os.WriteFile(filepath.Join(featureWT, "feature.txt"), []byte("f\n"), 0644); err != nil {
		return err
	}
	runGit(t, featureWT, "add", "feature.txt")
	runGit(t, featureWT, "commit", "-m", "feature")

	// Move main past origin and give its range a merge — of another branch, so
	// the feature stays outside main. The merge is what made the old
	// unconditional rebase flatten the history instead of fast-forwarding.
	otherWT := filepath.Join(req.WorkRoot, "other")
	addWorktree(t, mainRepo, otherWT, "other")
	if err := os.WriteFile(filepath.Join(otherWT, "other.txt"), []byte("o\n"), 0644); err != nil {
		return err
	}
	runGit(t, otherWT, "add", "other.txt")
	runGit(t, otherWT, "commit", "-m", "other branch")

	if err := os.WriteFile(filepath.Join(mainRepo, "main-own.txt"), []byte("m\n"), 0644); err != nil {
		return err
	}
	runGit(t, mainRepo, "add", "main-own.txt")
	runGit(t, mainRepo, "commit", "-m", "main own commit")
	runGit(t, mainRepo, "merge", "--no-ff", "-m", "Merge other branch", "other")

	// Record main's tip so the assert can tell a fast-forward from a rewrite:
	// a rewrite replaces every hash, so this commit stops being an ancestor.
	tip := runGitOutput(t, mainRepo, "rev-parse", "HEAD")
	if err := os.WriteFile(filepath.Join(req.WorkRoot, "main-before.txt"), []byte(tip+"\n"), 0644); err != nil {
		return err
	}

	req.MainRepo = mainRepo
	req.SourcePath = featureWT
	return nil
}
```
