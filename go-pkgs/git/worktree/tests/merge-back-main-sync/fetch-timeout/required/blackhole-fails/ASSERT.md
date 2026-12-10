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
	if resp.Err == "" {
		t.Fatal("a required fetch that times out must fail, got success")
	}
	if !strings.Contains(resp.Err, "main-sync") {
		t.Fatalf("error %q should mention main-sync", resp.Err)
	}
	if !strings.Contains(resp.Err, "timed out after 1s") {
		t.Fatalf("error %q should name the elapsed budget", resp.Err)
	}
	if !strings.Contains(resp.Err, "--fetch-timeout") {
		t.Fatalf("error %q should name the flag that raises the budget", resp.Err)
	}
	if !strings.Contains(resp.Err, "network/proxy") {
		t.Fatalf("error %q should suggest checking the network", resp.Err)
	}
	// The budget returned, not the remote's own connect timeout.
	if resp.Elapsed > 20*time.Second {
		t.Fatalf("MergeBack took %s; the 1s fetch budget did not bound it", resp.Elapsed)
	}
	if _, statErr := os.Stat(filepath.Join(req.MainRepo, "feature.txt")); statErr == nil {
		t.Fatal("feature.txt must not land when a required fetch times out")
	}
}
```
