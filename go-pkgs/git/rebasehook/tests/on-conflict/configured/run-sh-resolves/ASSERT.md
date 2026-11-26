## Expected

- Same outcome as the `on-conflict.sh` form; the second shell form is a
  first-class resolver.
- The `run-sh` marker exists, proving this file — not the sibling `.sh` — ran.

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
	if !resp.HookRan || !resp.Finished || resp.Resolved != 1 {
		t.Fatalf("outcome = %+v", resp)
	}
	if !markerExists(t, req.Repo, "run-sh") {
		t.Fatal("on-conflict/run.sh did not run")
	}
	if markerExists(t, req.Repo, "shell") {
		t.Fatal("the sibling on-conflict.sh ran; run.sh should have been the resolver")
	}
	if rebaseLeftInProgress(t, req.Repo) {
		t.Fatal("rebase still in progress")
	}
}
```