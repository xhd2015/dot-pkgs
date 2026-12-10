# Assert

```go
import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xhd2015/doctest/session"
)

func Assert(t *testing.T, d *session.Doctest, req *Request, resp *Response, err error) {
	if err != nil {
		t.Fatalf("unexpected runner error: %v", err)
	}
	if resp.Err == "" {
		t.Fatal("expected the main-sync replay to fail, got success")
	}
	if !strings.Contains(resp.Err, "main-sync") {
		t.Fatalf("error %q should mention main-sync", resp.Err)
	}

	// The decisive check: main is exactly where it was.
	before := strings.TrimSpace(readFileT(t, req.WorkRoot, "main-before.txt"))
	if now := runGitOutput(t, req.MainRepo, "rev-parse", "HEAD"); now != before {
		t.Fatalf("main moved from %s to %s; a failed replay must leave it alone", before, now)
	}
	// ...including the file the replay would have fought over.
	sharedBefore := strings.TrimSpace(readFileT(t, req.WorkRoot, "shared-before.txt"))
	if now := runGitOutput(t, req.MainRepo, "show", "HEAD:shared.txt"); now != sharedBefore {
		t.Fatalf("shared.txt is %q on main; want the pre-land %q", now, sharedBefore)
	}

	// No rebase is left parked for a later command to trip over.
	if inProgress(t, req.MainRepo) {
		t.Fatal("a rebase is still in progress on main after the failed sync")
	}
	if out := runGitOutput(t, req.MainRepo, "status", "--porcelain"); out != "" {
		t.Fatalf("main is dirty after the abort:\n%s", out)
	}

	// The land did not happen either.
	if _, statErr := os.Stat(filepath.Join(req.MainRepo, "feature.txt")); statErr == nil {
		t.Fatal("feature.txt landed on main even though the sync failed")
	}
	if !isAncestorT(t, req.MainRepo, before, "HEAD") {
		t.Fatal("main's pre-land tip is not an ancestor of HEAD")
	}
}

func readFileT(t *testing.T, dir, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	return string(b)
}

func inProgress(t *testing.T, repo string) bool {
	t.Helper()
	cmd := exec.Command("git", "-C", repo, "rev-parse", "--git-dir")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git rev-parse --git-dir: %v", err)
	}
	gitDir := strings.TrimSpace(string(out))
	if !filepath.IsAbs(gitDir) {
		gitDir = filepath.Join(repo, gitDir)
	}
	for _, name := range []string{"rebase-merge", "rebase-apply"} {
		if _, statErr := os.Stat(filepath.Join(gitDir, name)); statErr == nil {
			return true
		}
	}
	return false
}

func isAncestorT(t *testing.T, repo, ancestor, descendant string) bool {
	t.Helper()
	cmd := exec.Command("git", "-C", repo, "merge-base", "--is-ancestor", ancestor, descendant)
	return cmd.Run() == nil
}
```
