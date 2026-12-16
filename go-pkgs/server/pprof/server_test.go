package pprof

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func profileRequest(mux *http.ServeMux, method, target, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(method, target, strings.NewReader(body)))
	return rec
}

func TestPprofMountedPrefixesAndIndependentSwitches(t *testing.T) {
	paths := Paths{APIPrefix: "/admin", ProfilePrefix: "/diagnostics/go/"}
	first, second := http.NewServeMux(), http.NewServeMux()
	for _, mux := range []*http.ServeMux{first, second} {
		if err := Register(mux, ServerConfig{Paths: paths, Switch: NewMemorySwitch(false)}); err != nil {
			t.Fatal(err)
		}
	}
	for _, target := range []string{"/diagnostics/go", "/diagnostics/go/", paths.CapturePath("heap")} {
		if got := profileRequest(first, http.MethodGet, target, "").Code; got != http.StatusNotFound {
			t.Fatalf("disabled %s: HTTP %d", target, got)
		}
	}
	if got := profileRequest(first, http.MethodGet, "/api/pprof", "").Code; got != http.StatusNotFound {
		t.Fatalf("default control registered: HTTP %d", got)
	}

	if rec := profileRequest(first, http.MethodPut, paths.ControlPath(), `{"enabled":true}`); rec.Code != 200 || rec.Body.String() != "{\"enabled\":true}\n" {
		t.Fatalf("enable: HTTP %d %s", rec.Code, rec.Body.String())
	}
	if rec := profileRequest(second, http.MethodGet, paths.ControlPath(), ""); rec.Code != 200 || rec.Body.String() != "{\"enabled\":false}\n" {
		t.Fatalf("second switch: HTTP %d %s", rec.Code, rec.Body.String())
	}
	rec := profileRequest(first, http.MethodGet, paths.CapturePath("heap")+"?gc=1", "")
	if data := rec.Body.Bytes(); rec.Code != 200 || len(data) < 2 || data[0] != 0x1f || data[1] != 0x8b {
		t.Fatalf("heap: HTTP %d, %d bytes", rec.Code, rec.Body.Len())
	}
	rec = profileRequest(first, http.MethodGet, paths.CapturePath("heap")+"?seconds=1", "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("heap delta: HTTP %d", rec.Code)
	}
	if rec := profileRequest(first, http.MethodGet, "/diagnostics/go", ""); rec.Code != 301 || rec.Header().Get("Location") != "go/" {
		t.Fatalf("redirect: HTTP %d %s", rec.Code, rec.Header().Get("Location"))
	}
	if rec := profileRequest(http.DefaultServeMux, http.MethodGet, "/debug/pprof/heap", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("default mux: HTTP %d", rec.Code)
	}
}

type failingSwitch struct {
	MemorySwitch
}

func (*failingSwitch) SetEnabled(context.Context, bool) error {
	return errors.New("store unavailable")
}

func TestPprofFailedWriteLeavesSwitchDisabled(t *testing.T) {
	mux := http.NewServeMux()
	if err := Register(mux, ServerConfig{Switch: new(failingSwitch)}); err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{`{}`, `{"enabled":null}`, `{"enabled":"true"}`, `{"enabled":true} {}`} {
		if rec := profileRequest(mux, http.MethodPut, "/api/pprof", body); rec.Code != http.StatusBadRequest {
			t.Fatalf("%s: HTTP %d %s", body, rec.Code, rec.Body.String())
		}
	}
	if rec := profileRequest(mux, http.MethodPut, "/api/pprof", `{"enabled":true}`); rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), "store unavailable") {
		t.Fatalf("failed store: HTTP %d %s", rec.Code, rec.Body.String())
	}
	if rec := profileRequest(mux, http.MethodGet, "/api/pprof", ""); rec.Body.String() != "{\"enabled\":false}\n" {
		t.Fatalf("failed write changed the switch: %s", rec.Body.String())
	}
}

func TestPprofCanceledTimedCaptureStops(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		var started, stopped bool
		capture := timedCapture("trace", func(io.Writer) error {
			started = true
			cancel()
			return nil
		}, func() { stopped = true })
		req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/debug/pprof/trace?seconds=3600", nil)
		start := time.Now()
		capture.ServeHTTP(httptest.NewRecorder(), req)
		if !started || !stopped || time.Since(start) != 0 {
			t.Fatalf("capture started=%t stopped=%t after %s", started, stopped, time.Since(start))
		}
	})
}

func TestPprofMemoryDeltaUsesConfiguredHandlerAndSwitch(t *testing.T) {
	paths := Paths{ProfilePrefix: "/collect"}
	mux := http.NewServeMux()
	sw := NewMemorySwitch(false)
	var calls []string
	if err := Register(mux, ServerConfig{Paths: paths, Switch: sw, MemoryDeltaHandler: func(name string) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls = append(calls, name+":"+r.URL.Query().Get("seconds"))
			w.WriteHeader(http.StatusNoContent)
		})
	}}); err != nil {
		t.Fatal(err)
	}
	heap := paths.CapturePath("heap")
	if rec := profileRequest(mux, http.MethodGet, heap+"?seconds=90", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("disabled heap interval returned HTTP %d", rec.Code)
	}
	if err := sw.SetEnabled(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{heap + "?seconds=", heap + "?seconds=0", heap + "?seconds=3601", paths.CapturePath("block") + "?seconds=90"} {
		if rec := profileRequest(mux, http.MethodGet, target, ""); rec.Code != http.StatusBadRequest {
			t.Fatalf("%s returned HTTP %d", target, rec.Code)
		}
	}
	if rec := profileRequest(mux, http.MethodGet, heap, ""); rec.Code != http.StatusOK {
		t.Fatalf("heap snapshot returned HTTP %d", rec.Code)
	}
	for _, name := range []string{"heap", "allocs"} {
		if rec := profileRequest(mux, http.MethodGet, paths.CapturePath(name)+"?seconds=90", ""); rec.Code != http.StatusNoContent {
			t.Fatalf("%s interval returned HTTP %d", name, rec.Code)
		}
	}
	if got := strings.Join(calls, ","); got != "heap:90,allocs:90" {
		t.Fatalf("interval handler got %q", got)
	}
}
