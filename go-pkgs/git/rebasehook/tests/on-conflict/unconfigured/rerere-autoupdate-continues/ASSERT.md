## Expected

- `Finished` is true with no error: nothing was left for the operator, so the
  driver continues the rebase instead of stopping on it.
- The remembered resolution is what landed, and the branch is fully replayed.

```go
import (
	"os"
	"path/filepath"
	"testing"

	"github.com/xhd2015/doctest/session"
)

func Assert(t *testing.T, d *session.Doctest, req *Request, resp *Response, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("a stop git resolved itself must not fail the rebase: %v", err)
	}
	if !resp.Finished || resp.Paused {
		t.Fatalf("outcome = %+v, want Finished", resp)
	}
	if rebaseLeftInProgress(t, req.Repo) {
		t.Fatal("the rebase is still stopped; the driver left it half replayed")
	}
	data, readErr := os.ReadFile(filepath.Join(req.Repo, "stamp.txt"))
	if readErr != nil {
		t.Fatal(readErr)
	}
	if got := string(data); got != "resolved by hand\n" {
		t.Fatalf("stamp.txt = %q, want rerere's remembered resolution", got)
	}
	if log := mustGitIn(t, req.Repo, "log", "--oneline"); !strings.Contains(log, "target") {
		t.Fatalf("the replayed commit is missing:\n%s", log)
	}
}
```
