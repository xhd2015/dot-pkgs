# Scenario

**Feature**: a required fetch that times out is fatal

```
blackhole remote + 1s budget + FetchFail
  -> error naming --fetch-timeout and the network
  -> nothing lands
```

This is `wrk --merge-back --fetch` with a dead network: the caller demanded
freshness, so landing on a possibly stale tracking ref is not acceptable.

```go
import (
	"testing"
	"time"

	"github.com/xhd2015/doctest/session"
)

func Setup(t *testing.T, d *session.Doctest, req *Request) error {
	req.FetchTimeout = time.Second
	req.RequiredFetch = true
	return nil
}
```
