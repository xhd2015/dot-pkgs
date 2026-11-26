## Expected

- The resolver runs once per stop: `Rounds` is 2 and `Resolved` counts both
  paths.
- The rebase still finishes.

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
	if !resp.Finished {
		t.Fatalf("outcome = %+v", resp)
	}
	if resp.Rounds != 2 {
		t.Fatalf("rounds=%d, want 2 (one per conflicted commit)", resp.Rounds)
	}
	if resp.Resolved != 2 {
		t.Fatalf("resolved=%d, want 2", resp.Resolved)
	}
	if rebaseLeftInProgress(t, req.Repo) {
		t.Fatal("rebase still in progress")
	}
}
```