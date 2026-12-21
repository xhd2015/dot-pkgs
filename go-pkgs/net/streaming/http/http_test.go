package http_test

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/xhd2015/dot-pkgs/go-pkgs/net/streaming/core"
	streaminghttp "github.com/xhd2015/dot-pkgs/go-pkgs/net/streaming/http"
	"github.com/xhd2015/dot-pkgs/go-pkgs/net/streaming/models"
	"github.com/xhd2015/dot-pkgs/go-pkgs/net/streaming/types"
)

type codec struct{}

func (codec) Diff(prev, next []byte) ([]byte, error) {
	var p, n struct{ N int }
	_ = json.Unmarshal(prev, &p)
	_ = json.Unmarshal(next, &n)
	return json.Marshal(map[string]int{"from": p.N, "to": n.N})
}

func doc(n int) []byte { b, _ := json.Marshal(map[string]int{"n": n}); return b }

func readFrame(t *testing.T, r *bufio.Reader) models.Frame {
	t.Helper()
	var data string
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			t.Fatalf("read: %v", err)
		}
		line = strings.TrimRight(line, "\r\n")
		if strings.HasPrefix(line, "data: ") {
			data = strings.TrimPrefix(line, "data: ")
			break
		}
	}
	var f models.Frame
	if err := json.Unmarshal([]byte(data), &f); err != nil {
		t.Fatalf("decode frame %q: %v", data, err)
	}
	return f
}

func TestSSESnapshotThenPatchAndBackfill(t *testing.T) {
	now := time.Unix(1000, 0)
	hub := core.NewHub(core.Options{Now: func() time.Time { return now }})
	ch := hub.CreateChannel("board", codec{})
	_, _ = ch.Publish(doc(1))
	h := streaminghttp.NewHandler(hub, streaminghttp.Options{Heartbeat: time.Hour})
	srv := httptest.NewServer(h)
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/?channels=board", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	rd := bufio.NewReader(resp.Body)
	f1 := readFrame(t, rd)
	if f1.Kind != types.KindSnapshot || f1.Rev != 1 || f1.Channel != "board" || f1.V != 1 {
		t.Fatalf("first = %+v", f1)
	}
	_, _ = ch.Publish(doc(2))
	f2 := readFrame(t, rd)
	if f2.Kind != types.KindPatch || f2.Rev != 2 || f2.Base != 1 {
		t.Fatalf("second = %+v", f2)
	}
	cancel()

	// A reconnect with cursor rev=1 gets the backfill patch in its first frame.
	cursors := streaminghttp.EncodeCursors(map[string]models.Cursor{"board": {StreamID: f1.StreamID, Rev: 1}})
	ctx2, cancel2 := context.WithCancel(context.Background())
	defer cancel2()
	req2, _ := http.NewRequestWithContext(ctx2, http.MethodGet, srv.URL+"/?channels=board&cursors="+cursors, nil)
	resp2, err := http.DefaultClient.Do(req2)
	if err != nil {
		t.Fatal(err)
	}
	defer resp2.Body.Close()
	f3 := readFrame(t, bufio.NewReader(resp2.Body))
	if f3.Kind != types.KindPatch || f3.Base != 1 || f3.Rev != 2 {
		t.Fatalf("backfill = %+v", f3)
	}
}

func TestSSEInvalidChannelAndTransform(t *testing.T) {
	hub := core.NewHub(core.Options{NewStreamID: func() types.StreamID { return "s1" }})
	ch := hub.CreateChannel("c", codec{})
	_, _ = ch.Publish(doc(1))
	tr := streaminghttp.NewHandler(hub, streaminghttp.Options{
		Heartbeat: time.Hour,
		TransformFrame: func(r *http.Request, sub models.Subscription, f models.Frame) (models.Frame, error) {
			if f.Kind == types.KindSnapshot {
				f.Doc = json.RawMessage(`{"mapped":true}`)
			}
			return f, nil
		},
	})
	rec := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodGet, "/?channels=missing", nil)
	tr.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "unknown update channel") {
		t.Fatalf("invalid channel response: %d %s", rec.Code, rec.Body.String())
	}

	srv := httptest.NewServer(tr)
	defer srv.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req2, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/?channels=c", nil)
	resp, err := http.DefaultClient.Do(req2)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	f := readFrame(t, bufio.NewReader(resp.Body))
	if string(f.Doc) != `{"mapped":true}` {
		t.Fatalf("transform not applied: %s", f.Doc)
	}
}

func TestCursorRoundTrip(t *testing.T) {
	in := map[string]models.Cursor{"board": {StreamID: "s1", Rev: 42}}
	encoded := streaminghttp.EncodeCursors(in)
	out, err := streaminghttp.DecodeCursors(encoded)
	if err != nil || out["board"].Rev != 42 || out["board"].StreamID != "s1" {
		t.Fatalf("round trip: %+v err=%v", out, err)
	}
	if _, err := streaminghttp.DecodeCursors("not-base64!"); err == nil {
		t.Fatal("expected decode error")
	}
}
