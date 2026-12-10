# Scenario

**Feature**: the same missing remote branch, with a required fetch

```
empty bare origin (no master) + FetchFail
  -> fetch fails -> fatal error naming the budget flag
  -> nothing lands
```

This is what `wrk --merge-back --fetch` asks for: a caller that demanded
freshness must not land on a possibly stale ref.

```go
import (
	"testing"

	"github.com/xhd2015/doctest/session"
)

func Setup(t *testing.T, d *session.Doctest, req *Request) error {
	req.RequiredFetch = true
	return nil
}
```
