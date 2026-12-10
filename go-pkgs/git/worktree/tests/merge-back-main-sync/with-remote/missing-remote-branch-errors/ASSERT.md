# Assert

```go
import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xhd2015/doctest/session"
)

func Assert(t *testing.T, d *session.Doctest, req *Request, resp *Response, err error) {
	if err != nil {
		t.Fatalf("unexpected runner error: %v", err)
	}
	// A soft fetch must not stop the land.
	if resp.Err != "" {
		t.Fatalf("soft fetch failure should not fail the land, got %q", resp.Err)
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
	if !strings.Contains(warn, "git fetch origin master failed") {
		t.Fatalf("stderr %q should name the fetch that failed", warn)
	}
	// The warning form must not advertise the CLI flag: the land did not stop.
	if strings.Contains(warn, "--fetch-timeout") {
		t.Fatalf("advisory warning %q should not name --fetch-timeout", warn)
	}
	if _, statErr := os.Stat(filepath.Join(req.MainRepo, "feature.txt")); statErr != nil {
		t.Fatalf("feature.txt should have landed: %v", statErr)
	}
}
```
