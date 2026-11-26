# Scenario

**Feature**: a stop git itself resolved (rerere autoupdate) is continued, not paused

```
# same conflict resolved once by hand, then replayed with rerere.autoupdate on
record a resolution -> replay the same conflict -> git stages it, nothing unmerged
                    -> Run({"rebase","up"}) -> Finished, not Paused
```

## Steps

1. Build a repository where a feature commit and the upstream commit rewrite the
   same line, with `rerere.enabled=true` and `rerere.autoupdate=true`.
2. Rebase once and resolve the conflict by hand, so rerere records the resolution.
3. Build the same conflict again on a fresh pair of branches and let `Run` rebase.

## Context

- This is the shape that failed a real land: with `rerere.autoupdate=true`, git
  stages its remembered resolution and stops **with no unmerged path**. Judging the
  stop by "no conflicts means the operator paused" leaves the branch half replayed.
- The rebase's own todo distinguishes it: an unfinished replay ends in a `pick`
  line, while an operator stop (`break`, `edit`) ends in that verb.

```go
import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xhd2015/doctest/session"
)

func gitIn(t *testing.T, dir string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = gitEnv()
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func mustGitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := gitIn(t, dir, args...)
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return out
}

func writeIn(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}

func Setup(t *testing.T, d *session.Doctest, req *Request) error {
	t.Helper()
	root := filepath.Join(req.WorkRoot, "rerere-repo")
	if err := os.MkdirAll(root, 0755); err != nil {
		return err
	}
	mustGitIn(t, root, "init", "-b", "main")
	mustGitIn(t, root, "config", "user.email", "test@test.com")
	mustGitIn(t, root, "config", "user.name", "Test")
	mustGitIn(t, root, "config", "rerere.enabled", "true")
	mustGitIn(t, root, "config", "rerere.autoupdate", "true")
	writeIn(t, filepath.Join(root, "stamp.txt"), "base\n")
	mustGitIn(t, root, "add", "-A")
	mustGitIn(t, root, "commit", "-m", "base")
	base := mustGitIn(t, root, "rev-parse", "HEAD")

	mustGitIn(t, root, "checkout", "-b", "up")
	writeIn(t, filepath.Join(root, "stamp.txt"), "upstream\n")
	mustGitIn(t, root, "add", "-A")
	mustGitIn(t, root, "commit", "-m", "upstream")

	// Record a resolution for exactly this conflict.
	mustGitIn(t, root, "checkout", "-b", "record", base)
	writeIn(t, filepath.Join(root, "stamp.txt"), "feature\n")
	mustGitIn(t, root, "add", "-A")
	mustGitIn(t, root, "commit", "-m", "record")
	if out, err := gitIn(t, root, "rebase", "up"); err == nil {
		t.Fatalf("the recording rebase was expected to conflict:\n%s", out)
	}
	writeIn(t, filepath.Join(root, "stamp.txt"), "resolved by hand\n")
	mustGitIn(t, root, "add", "stamp.txt")
	cmd := exec.Command("git", "-C", root, "rebase", "--continue")
	cmd.Env = append(gitEnv(), "GIT_EDITOR=true")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("recording continue: %v\n%s", err, out)
	}
	if entries := mustGitIn(t, root, "rev-parse", "--absolute-git-dir"); entries == "" {
		t.Fatal("no git directory")
	}

	// The replay: the same conflict on a fresh branch pair.
	mustGitIn(t, root, "checkout", "-b", "target", base)
	writeIn(t, filepath.Join(root, "stamp.txt"), "feature\n")
	mustGitIn(t, root, "add", "-A")
	mustGitIn(t, root, "commit", "-m", "target")

	req.Repo = root
	req.MainRepo = root
	req.Args = []string{"rebase", "up"}
	return nil
}
```
