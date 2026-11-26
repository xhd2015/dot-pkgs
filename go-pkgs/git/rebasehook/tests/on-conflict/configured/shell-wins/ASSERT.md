## Expected

- `on-conflict.sh` is the resolver; the other two forms never run.
- Exactly one marker exists.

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
		t.Fatalf("outcome = %+v", resp)
	}
	if !markerExists(t, req.Repo, "shell") {
		t.Fatal("on-conflict.sh did not run")
	}
	for _, other := range []string{"run-sh", "go"} {
		if markerExists(t, req.Repo, other) {
			t.Fatalf("%s form ran; on-conflict.sh must win", other)
		}
	}
}
```