## Expected

- The rebase finishes: the resolver was available even though the commit being
  replayed predates it.
- The resolver's marker proves the pinned copy actually ran, and every replayed
  commit is on the branch.

```go
import (
	"strings"
	"testing"

	"github.com/xhd2015/doctest/session"
)

func Assert(t *testing.T, d *session.Doctest, req *Request, resp *Response, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("a resolver committed above the conflict must still run: %v", err)
	}
	if !resp.Finished || !resp.HookRan || resp.Resolved == 0 {
		t.Fatalf("outcome = %+v, want Finished with a resolved path", resp)
	}
	if !strings.Contains(resp.Hook, "Go hook") {
		t.Fatalf("Hook=%q, want the Go form", resp.Hook)
	}
	if !markerExists(t, req.Repo, "go") {
		t.Fatal("the pinned resolver did not run")
	}
	if rebaseLeftInProgress(t, req.Repo) {
		t.Fatal("the rebase is still in progress")
	}
	if log := git(t, req.Repo, "log", "--oneline"); !strings.Contains(log, "add on-conflict resolver") {
		t.Fatalf("the resolver commit is missing from the replayed branch:\n%s", log)
	}
}
```
