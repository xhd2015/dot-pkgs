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
	if resp.Err == "" {
		t.Fatal("a required fetch failure must fail, got success")
	}
	if !strings.Contains(resp.Err, "main-sync") {
		t.Fatalf("error %q should mention main-sync", resp.Err)
	}
	// The fatal form tells the operator how to move on.
	if !strings.Contains(resp.Err, "--fetch-timeout") {
		t.Fatalf("fatal error %q should name --fetch-timeout", resp.Err)
	}
	if !strings.Contains(resp.Err, "network/proxy") {
		t.Fatalf("fatal error %q should suggest checking the network", resp.Err)
	}
	// And nothing landed.
	if _, statErr := os.Stat(filepath.Join(req.MainRepo, "feature.txt")); statErr == nil {
		t.Fatal("feature.txt must not land when a required fetch fails")
	}
}
```
