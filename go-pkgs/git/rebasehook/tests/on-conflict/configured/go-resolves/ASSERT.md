## Expected

- The driver built the package with `go build ./script/git/hooks/rebase/on-conflict`
  and ran the binary with `on-conflict/` as cwd.
- The rebase finishes and the stamp is the new parent's hash.

```go
import (
	"os/exec"
	"strings"
	"testing"

	"github.com/xhd2015/doctest/session"
)

func Assert(t *testing.T, d *session.Doctest, req *Request, resp *Response, err error) {
	t.Helper()
	if _, lookErr := exec.LookPath("go"); lookErr != nil {
		t.Skip("go not available on PATH")
	}
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !resp.HookRan || !resp.Finished || resp.Resolved != 1 {
		t.Fatalf("outcome = %+v", resp)
	}
	if !markerExists(t, req.Repo, "go") {
		t.Fatal("the Go resolver did not run")
	}
	if !strings.Contains(resp.Hook, "Go hook") {
		t.Fatalf("Hook=%q, want the Go form", resp.Hook)
	}
	if rebaseLeftInProgress(t, req.Repo) {
		t.Fatal("rebase still in progress")
	}
}
```