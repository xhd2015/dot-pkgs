## Expected

- `Paused` is true, `Finished` is false, and no error is returned: the operator
  asked for that stop, so it is not a failure.
- The resolver never ran, and the rebase is still in progress.

```go
import (
	"testing"

	"github.com/xhd2015/doctest/session"
)

func Assert(t *testing.T, d *session.Doctest, req *Request, resp *Response, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("a break is not an error: %v", err)
	}
	if !resp.Paused || resp.Finished {
		t.Fatalf("outcome = %+v, want Paused", resp)
	}
	if resp.HookRan {
		t.Fatal("the resolver must not be consulted for a stop without conflicts")
	}
	if !rebaseLeftInProgress(t, req.Repo) {
		t.Fatal("the rebase should still be in progress at the break")
	}
}
```
