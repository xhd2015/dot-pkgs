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
	if resp.Err != "" {
		t.Fatalf("unexpected error: %s", resp.Err)
	}

	// SETUP recorded main's tip before the land. A rewrite replaces every hash,
	// so that commit stops being an ancestor; a fast-forward keeps it.
	before := readMarker(t, req.WorkRoot, "main-before.txt")
	if !isAncestor(t, req.MainRepo, before, "HEAD") {
		t.Fatalf("main no longer contains its pre-land tip %s: history was rewritten", before)
	}

	// The merge in main's own range survived. The old unconditional rebase
	// dropped it while keeping the files, which is what hid the incident.
	if n := runGitOutput(t, req.MainRepo, "rev-list", "--merges", "--count", "origin/master..HEAD"); n != "1" {
		t.Fatalf("merge commits ahead of origin = %s, want 1 (the merge was dropped)", n)
	}

	// Everything main already had is still there — its own commit, the other
	// branch's commit and their merge — plus the one feature commit the land
	// added: 4 commits ahead of origin, not a replayed range.
	if n := runGitOutput(t, req.MainRepo, "rev-list", "--count", "origin/master..HEAD"); n != "4" {
		t.Fatalf("main is %s commits ahead of origin, want 4", n)
	}

	// And the land still happened.
	for _, name := range []string{"main-own.txt", "other.txt", "feature.txt"} {
		if _, statErr := os.Stat(filepath.Join(req.MainRepo, name)); statErr != nil {
			t.Fatalf("%s missing on main: %v", name, statErr)
		}
	}
}

func readMarker(t *testing.T, workRoot, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(workRoot, name))
	if err != nil {
		t.Fatalf("read marker %s: %v", name, err)
	}
	return strings.TrimSpace(string(b))
}

func isAncestor(t *testing.T, repo, ancestor, descendant string) bool {
	t.Helper()
	cmd := exec.Command("git", "-C", repo, "merge-base", "--is-ancestor", ancestor, descendant)
	return cmd.Run() == nil
}
```
