package routeprefix

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNormalizeRoutePrefix(t *testing.T) {
	cases := map[string]string{
		"":              "",
		"/":             "",
		"////":          "",
		"my-app":        "/my-app",
		"/my-app":       "/my-app",
		"/my-app/":      "/my-app",
		" /my-app// ":   "/my-app",
		"/nested/app//": "/nested/app",
	}
	for input, want := range cases {
		if got := NormalizeRoutePrefix(input); got != want {
			t.Fatalf("NormalizeRoutePrefix(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestMountRoutePrefixStripsPrefix(t *testing.T) {
	handler := MountRoutePrefix("/my-app", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(r.URL.Path))
	}))

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/my-app/ping", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if got := rec.Body.String(); got != "/ping" {
		t.Fatalf("body = %q, want stripped path", got)
	}

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/ping", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unprefixed status = %d, want 404", rec.Code)
	}
}

func TestMountRoutePrefixLeavesRootUnchanged(t *testing.T) {
	called := false
	handler := MountRoutePrefix("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		_, _ = w.Write([]byte(r.URL.Path))
	}))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/ping", nil))
	if !called || rec.Body.String() != "/ping" {
		t.Fatalf("root prefix changed the handler: called=%v body=%q", called, rec.Body.String())
	}
}

func TestMountRoutePrefixRedirectsBarePrefix(t *testing.T) {
	handler := MountRoutePrefix("/my-app", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/my-app", nil))
	if rec.Code != http.StatusTemporaryRedirect {
		t.Fatalf("status = %d, want 307", rec.Code)
	}
	if got := rec.Header().Get("Location"); !strings.HasSuffix(got, "/my-app/") {
		t.Fatalf("redirect location = %q", got)
	}
}
