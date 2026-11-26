## Expected

- The setting belongs to the repository, so a worktree that predates the hook
  still resolves: the driver falls back to the main checkout.
- The resolver operates on the checkout being rebased, not on the main one:
  `REVISION.txt` is staged in the worktree.

```go
import (
	"testing"

	"github.com/xhd2015/doctest/session"
)

func Assert(t *testing.T, d *session.Doctest, req *Request, resp *Response, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !resp.HookRan || !resp.Finished {
		t.Fatalf("outcome = %+v, want the main-checkout resolver to run", resp)
	}
	// The resolver came from the main checkout but operated on the worktree:
	// its own marker lands in the checkout being rebased.
	if !markerExists(t, req.Repo, "main-only") {
		t.Fatal("the main checkout's resolver did not run")
	}
	if got := unmerged(t, req.Repo); len(got) != 0 {
		t.Fatalf("unmerged in the worktree: %v", got)
	}
	if rebaseLeftInProgress(t, req.Repo) {
		t.Fatal("rebase still in progress")
	}
	if dirty := git(t, req.MainRepo, "status", "--porcelain"); dirty != "" {
		t.Fatalf("the main checkout was modified: %q", dirty)
	}
}
```