## Expected

- `ErrHookFailed`: a resolver that cannot do its job is a hard failure, not a
  silent fallback to "unresolved".
- The rebase is untouched and the conflict is still unmerged.

```go
import (
	"testing"

	"github.com/xhd2015/doctest/session"
)

func Assert(t *testing.T, d *session.Doctest, req *Request, resp *Response, err error) {
	t.Helper()
	if err == nil {
		t.Fatal("expected an error")
	}
	if resp.ErrClass != "hook-failed" {
		t.Fatalf("ErrClass=%q, want hook-failed", resp.ErrClass)
	}
	if !resp.HookRan {
		t.Fatal("HookRan should record that the resolver was attempted")
	}
	if !rebaseLeftInProgress(t, req.Repo) {
		t.Fatal("the rebase must stay paused")
	}
}
```