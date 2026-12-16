package pprof

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPprofClientSavesOnlyCompleteResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-token" {
			http.Error(w, "missing token", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/mounted/admin/pprof":
			fmt.Fprint(w, `{"enabled":true}`)
		case "/mounted/diagnostics/profile":
			if r.URL.Query().Get("seconds") != "30" {
				http.Error(w, "wrong duration", http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Length", "20")
			fmt.Fprint(w, "truncated")
		case "/mounted/diagnostics/trace":
			if r.URL.Query().Get("seconds") != "1" {
				http.Error(w, "wrong duration", http.StatusBadRequest)
				return
			}
			fmt.Fprint(w, "trace")
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	dir := t.TempDir()
	out := filepath.Join(dir, "capture")
	if err := os.WriteFile(out, []byte("original"), 0644); err != nil {
		t.Fatal(err)
	}
	c := Client{
		BaseURL:     server.URL + "/mounted/",
		Paths:       Paths{APIPrefix: "/admin", ProfilePrefix: "/diagnostics"},
		BearerToken: "test-token",
	}
	if err := c.Run(t.Context(), Request{Action: "cpu", Out: out}, io.Discard); err == nil || !strings.Contains(err.Error(), "unexpected EOF") {
		t.Fatalf("truncated download: %v", err)
	}
	body, err := os.ReadFile(out)
	if err != nil || string(body) != "original" {
		t.Fatalf("file after interrupted download = %q, %v", body, err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("download files = %v, %v", entries, err)
	}
	if err := c.Run(t.Context(), Request{Action: "trace", Out: out}, io.Discard); err != nil {
		t.Fatal(err)
	}
	body, err = os.ReadFile(out)
	if err != nil || string(body) != "trace" {
		t.Fatalf("download = %q, %v", body, err)
	}
	info, err := os.Stat(out)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0077 != 0 {
		t.Fatalf("download permissions = %o", info.Mode().Perm())
	}
}

func TestPprofClientRejectsRedirects(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/pprof" {
			http.Redirect(w, r, "/redirected", http.StatusFound)
			return
		}
		fmt.Fprint(w, `{"enabled":true}`)
	}))
	defer server.Close()
	client := Client{BaseURL: server.URL}
	err := client.Run(context.Background(), Request{Action: "status"}, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "HTTP 302") {
		t.Fatalf("redirect: %v", err)
	}
}

func TestPprofClientSendsMemoryDurationOnlyWhenRequested(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/pprof" {
			fmt.Fprint(w, `{"enabled":true}`)
			return
		}
		fmt.Fprint(w, r.URL.Path, "|", r.URL.RawQuery)
	}))
	defer server.Close()
	c := Client{BaseURL: server.URL}
	for _, tc := range []struct {
		action, seconds, query string
	}{
		{"heap", "", ""},
		{"heap", "90", "seconds=90"},
		{"allocs", "90", "seconds=90"},
	} {
		out := filepath.Join(t.TempDir(), "capture")
		if err := c.Run(t.Context(), Request{Action: tc.action, Seconds: tc.seconds, Out: out}, io.Discard); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(out)
		if want := "/debug/pprof/" + tc.action + "|" + tc.query; err != nil || string(data) != want {
			t.Fatalf("capture = %q, want %q, error %v", data, want, err)
		}
	}
}
