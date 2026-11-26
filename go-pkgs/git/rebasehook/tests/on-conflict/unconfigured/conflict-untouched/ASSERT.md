## Expected

- `ErrConflict` and no resolver run.
- The rebase is still in progress with `REVISION.txt` unmerged: exactly what a
  bare `git rebase` leaves behind.

```go
import (
	"strings"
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
	if resp.HookRan || resp.Hook != "" {
		t.Fatalf("no resolver is configured, yet HookRan=%v Hook=%q", resp.HookRan, resp.Hook)
	}
	if !rebaseLeftInProgress(t, req.Repo) {
		t.Fatal("the rebase must stay in progress")
	}
	got := unmerged(t, req.Repo)
	if len(got) != 1 || got[0] != "REVISION.txt" {
		t.Fatalf("unmerged=%v, want [REVISION.txt]", got)
	}
	if !strings.Contains(resp.Output, "CONFLICT") {
		t.Fatalf("git's conflict output was not forwarded:\n%s", resp.Output)
	}
}
```
