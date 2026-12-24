package client

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// TestDialContextCarriesHTTPAndWebSocket proves the seam a tunnelled host
// needs: with DialContext set, the JSON session calls and the WebSocket dials
// of Attach and RunExec all arrive through it, so a pty session rides the same
// transport as every other request.
func TestDialContextCarriesHTTPAndWebSocket(t *testing.T) {
	upgrader := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/terminal/sessions":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"sessions":[],"total_pages":1}`))
		case "/api/terminal":
			conn, err := upgrader.Upgrade(w, r, nil)
			if err != nil {
				return
			}
			defer conn.Close()
			_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"session_id","session_id":"session-1"}`))
			for {
				if _, _, err := conn.ReadMessage(); err != nil {
					return
				}
			}
		case "/api/exec/ws":
			conn, err := upgrader.Upgrade(w, r, nil)
			if err != nil {
				return
			}
			defer conn.Close()
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
			_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"exit","code":7}`))
		}
	}))
	defer srv.Close()

	host, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var dials []string
	c := NewClient(srv.URL)
	c.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		mu.Lock()
		dials = append(dials, addr)
		mu.Unlock()
		var d net.Dialer
		return d.DialContext(ctx, network, addr)
	}

	if _, err := c.List(); err != nil {
		t.Fatalf("List through DialContext: %v", err)
	}

	attachDone := make(chan error, 1)
	go func() {
		_, err := AttachWithIO(c, ConnectOptions{SessionID: "session-1", SkipTTYCheck: true}, strings.NewReader(""), io.Discard, io.Discard)
		attachDone <- err
	}()
	select {
	case err := <-attachDone:
		if err != nil {
			t.Fatalf("Attach through DialContext: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("attach did not finish")
	}

	code, err := RunExec(c, ExecOptions{
		Argv:         []string{"true"},
		SkipTTYCheck: true,
		Stdin:        strings.NewReader(""),
		Stdout:       io.Discard,
	})
	if err != nil {
		t.Fatalf("RunExec through DialContext: %v", err)
	}
	if code != 7 {
		t.Fatalf("exec exit code = %d, want 7", code)
	}

	mu.Lock()
	got := append([]string(nil), dials...)
	mu.Unlock()
	if len(got) < 3 {
		t.Fatalf("dials = %v, want one per request (list, attach, exec)", got)
	}
	for _, addr := range got {
		if addr != host.Host {
			t.Fatalf("dial addr = %q, want %q", addr, host.Host)
		}
	}
}

// TestNoDialContextDialsDirectly guards the default: a Client without the
// field keeps using the process's own dialer.
func TestNoDialContextDialsDirectly(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"sessions":[],"total_pages":1}`))
	}))
	defer srv.Close()
	if _, err := NewClient(srv.URL).List(); err != nil {
		t.Fatalf("direct List: %v", err)
	}
}
