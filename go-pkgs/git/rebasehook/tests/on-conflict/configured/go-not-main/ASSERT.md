## Expected

- A Go directory that is not `package main` is not a resolver: the driver reports
  a plain conflict and never builds anything.
- The rebase stays where git left it.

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
	if resp.HookRan {
		t.Fatal("a non-main package must not be treated as a resolver")
	}
	if !rebaseLeftInProgress(t, req.Repo) {
		t.Fatal("the driver must leave the rebase as git left it")
	}
	if got := unmerged(t, req.Repo); len(got) == 0 {
		t.Fatal("the conflict should still be unmerged")
	}
}
```