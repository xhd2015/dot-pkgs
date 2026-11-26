## Expected

- The rebase finished: the feature commit sits on the new base.
- `Resolved` is 1, `HookRan` is true, `Rounds` is 1.
- Only the shell form left a marker.

```go
import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/xhd2015/doctest/session"
)

func Assert(t *testing.T, d *session.Doctest, req *Request, resp *Response, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !resp.HookRan || !resp.Finished || resp.Paused {
		t.Fatalf("outcome = %+v, want a finished hook-resolved rebase", resp)
	}
	if resp.Rounds != 1 || resp.Resolved != 1 {
		t.Fatalf("rounds=%d resolved=%d, want 1/1", resp.Rounds, resp.Resolved)
	}
	if !markerExists(t, req.Repo, "shell") {
		t.Fatal("the shell resolver did not run")
	}
	if !strings.Contains(resp.Hook, "on-conflict.sh") {
		t.Fatalf("Hook=%q, want the shell form", resp.Hook)
	}
	if got := unmerged(t, req.Repo); len(got) != 0 {
		t.Fatalf("unmerged after resolve: %v", got)
	}
	if rebaseLeftInProgress(t, req.Repo) {
		t.Fatal("rebase still in progress after the resolver cleared it")
	}
	// Both sides survived: the resolver only rewrote the stamp.
	if got := readFile(t, filepath.Join(req.Repo, "feature.txt")); got != "feature\n" {
		t.Fatalf("feature.txt = %q", got)
	}
	if got := readFile(t, filepath.Join(req.Repo, "main.txt")); got != "main\n" {
		t.Fatalf("main.txt = %q", got)
	}
	// The stamp is the new parent's hash, the value the generator writes.
	want := git(t, req.Repo, "rev-parse", "HEAD^") + "+1"
	if got := readFile(t, filepath.Join(req.Repo, "REVISION.txt")); got != want {
		t.Fatalf("REVISION.txt = %q, want %q", got, want)
	}
}
```