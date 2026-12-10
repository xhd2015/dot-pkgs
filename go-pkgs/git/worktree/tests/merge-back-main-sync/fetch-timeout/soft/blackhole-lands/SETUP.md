# Scenario

**Feature**: a bounded soft fetch does not stop the land

```
blackhole remote + 1s soft budget
  -> warning: … timed out after 1s … landing on the local tracking ref
  -> Action=merged
```

```go
import (
	"bytes"
	"testing"
	"time"

	"github.com/xhd2015/doctest/session"
)

func Setup(t *testing.T, d *session.Doctest, req *Request) error {
	req.FetchTimeout = time.Second
	req.Stderr = &bytes.Buffer{}
	return nil
}
```
