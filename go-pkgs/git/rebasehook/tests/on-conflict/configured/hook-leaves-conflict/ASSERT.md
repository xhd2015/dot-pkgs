## Expected

- Exit status alone is not proof: the driver re-checks the unmerged set and
  refuses to continue.
- `ErrConflict` with the path still listed; the rebase is still paused.

```go
import (
	"testing"

	"github.com/xhd2015/doctest/session"
)

func Assert(t *testing.T, d *session.Doctest, req *Request, resp *Response, err error) {
	t.Helper()
	if err == nil {
		t.Fatal("expected a conflict error")
	}
	if resp.ErrClass != "conflict" {
		t.Fatalf("ErrClass=%q, want conflict", resp.ErrClass)
	}
	if !resp.HookRan {
		t.Fatal("the resolver ran")
	}
	if !markerExists(t, req.Repo, "noop") {
		t.Fatal("noop resolver marker missing")
	}
	if len(resp.Conflicts) == 0 {
		t.Fatal("the outcome should name the paths still in conflict")
	}
	if !rebaseLeftInProgress(t, req.Repo) {
		t.Fatal("a half-resolved rebase must not be continued")
	}
	if got := unmerged(t, req.Repo); len(got) == 0 {
		t.Fatal("conflict was staged anyway")
	}
}
```