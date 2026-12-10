# Assert

```go
import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xhd2015/doctest/session"
)

func Assert(t *testing.T, d *session.Doctest, req *Request, resp *Response, err error) {
	if err != nil {
		t.Fatalf("unexpected runner error: %v", err)
	}
	if resp.Err != "" {
		t.Fatalf("a soft timeout must not fail the land, got %q", resp.Err)
	}
	if resp.Action != "merged" {
		t.Fatalf("Action=%q want merged", resp.Action)
	}
	warn := ""
	if req.Stderr != nil {
		warn = req.Stderr.String()
	}
	if !strings.Contains(warn, "warning: main-sync skipped:") {
		t.Fatalf("stderr %q should warn that main-sync was skipped", warn)
	}
	// The budget that blew is named, so the operator knows what ran out.
	if !strings.Contains(warn, "timed out after 1s") {
		t.Fatalf("stderr %q should name the elapsed budget", warn)
	}
	// The budget is what returned, not the remote: without a deadline this
	// hangs until git's own connect timeout, which is far longer.
	if resp.Elapsed > 20*time.Second {
		t.Fatalf("MergeBack took %s; the 1s fetch budget did not bound it", resp.Elapsed)
	}
	if _, statErr := os.Stat(filepath.Join(req.MainRepo, "feature.txt")); statErr != nil {
		t.Fatalf("feature.txt should have landed on the local tracking ref: %v", statErr)
	}
	// A killed fetch leaves nothing behind that would block the next command.
	gitDir := runGitOutput(t, req.MainRepo, "rev-parse", "--absolute-git-dir")
	for _, name := range []string{"rebase-merge", "rebase-apply", "index.lock", "FETCH_HEAD.lock"} {
		if _, statErr := os.Stat(filepath.Join(gitDir, name)); statErr == nil {
			t.Fatalf("%s was left behind by the killed fetch", name)
		}
	}
}
```
