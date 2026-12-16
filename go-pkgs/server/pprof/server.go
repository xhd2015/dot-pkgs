package pprof

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"path"
	"runtime"
	"runtime/pprof"
	"runtime/trace"
	"strconv"
	"strings"
	"time"
)

// Switch is the caller's storage policy. A successful SetEnabled commits the
// supplied value. Implementations must support concurrent requests.
type Switch interface {
	Enabled(context.Context) (bool, error)
	SetEnabled(context.Context, bool) error
}

// ServerConfig configures explicitly mounted diagnostic routes.
type ServerConfig struct {
	Paths       Paths
	Switch      Switch
	CommandLine []string

	// MemoryDeltaHandler supplies the standard net/http/pprof handler for heap
	// and allocs interval requests. A nil factory leaves intervals unavailable.
	MemoryDeltaHandler func(name string) http.Handler
}

// Status is the JSON representation of the runtime diagnostics switch.
type Status struct {
	Enabled bool `json:"enabled"`
}

// Register mounts the switch and diagnostic routes on the supplied mux.
func Register(mux *http.ServeMux, cfg ServerConfig) error {
	if cfg.Switch == nil {
		return fmt.Errorf("pprof switch storage is required")
	}
	if err := cfg.Paths.validate(); err != nil {
		return err
	}

	p := cfg.Paths
	commandLine := strings.Join(cfg.CommandLine, "\x00")
	mux.HandleFunc(p.ControlPath(), func(w http.ResponseWriter, r *http.Request) {
		control(w, r, cfg.Switch)
	})
	capture := func(pattern string, allowSymbolPost bool, handler http.HandlerFunc) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			enabled, err := cfg.Switch.Enabled(r.Context())
			if err != nil {
				writeError(w, http.StatusInternalServerError, "read pprof switch: "+err.Error())
				return
			}
			if !enabled {
				http.NotFound(w, r)
				return
			}
			if r.Method != http.MethodGet && !(allowSymbolPost && r.Method == http.MethodPost) {
				allow := http.MethodGet
				if allowSymbolPost {
					allow += ", " + http.MethodPost
				}
				w.Header().Set("Allow", allow)
				writeError(w, http.StatusMethodNotAllowed, "method not allowed")
				return
			}
			// Runtime enable has the same lifetime as enable at startup.
			_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})
			w.Header().Set("X-Content-Type-Options", "nosniff")
			handler(w, r)
		})
	}
	base := strings.TrimSuffix(p.CapturePath(""), "/")
	capture(base, false, func(w http.ResponseWriter, r *http.Request) {
		// A relative redirect retains the prefix of a caller's mounted mux.
		w.Header().Set("Location", url.PathEscape(path.Base(r.URL.Path))+"/")
		w.WriteHeader(http.StatusMovedPermanently)
	})
	capture(p.CapturePath(""), false, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != p.CapturePath("") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, "<!doctype html><title>Go runtime profiles</title><h1>Go runtime profiles</h1><ul>")
		for _, name := range append(profiles(), "profile", "trace", "cmdline", "symbol") {
			fmt.Fprintf(w, "<li><a href=%q>%s</a></li>", name, html.EscapeString(name))
		}
		fmt.Fprint(w, "</ul>")
	})
	capture(p.CapturePath("profile"), false, timedCapture("cpu", pprof.StartCPUProfile, pprof.StopCPUProfile))
	capture(p.CapturePath("trace"), false, timedCapture("trace", trace.Start, trace.Stop))
	capture(p.CapturePath("cmdline"), false, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		fmt.Fprint(w, commandLine)
	})
	capture(p.CapturePath("symbol"), true, symbols)
	for _, name := range profiles() {
		var delta http.Handler
		if cfg.MemoryDeltaHandler != nil && isMemoryProfile(name) {
			delta = cfg.MemoryDeltaHandler(name)
		}
		capture(p.CapturePath(name), false, func(w http.ResponseWriter, r *http.Request) {
			writeProfile(w, r, name, delta)
		})
	}
	return nil
}

func control(w http.ResponseWriter, r *http.Request, storage Switch) {
	w.Header().Set("Cache-Control", "no-store")
	var enabled bool
	switch r.Method {
	case http.MethodGet:
		current, err := storage.Enabled(r.Context())
		if err != nil {
			writeError(w, http.StatusInternalServerError, "read pprof switch: "+err.Error())
			return
		}
		enabled = current
	case http.MethodPut:
		var body struct {
			Enabled *bool `json:"enabled"`
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		if err := dec.Decode(&body); err != nil || body.Enabled == nil || dec.Decode(new(any)) != io.EOF {
			writeError(w, http.StatusBadRequest, `body must be {"enabled": true|false}`)
			return
		}
		enabled = *body.Enabled
		if err := storage.SetEnabled(r.Context(), enabled); err != nil {
			writeError(w, http.StatusInternalServerError, "write pprof switch: "+err.Error())
			return
		}
	default:
		w.Header().Set("Allow", "GET, PUT")
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	writeJSON(w, http.StatusOK, Status{Enabled: enabled})
}

func writeError(w http.ResponseWriter, status int, message string) {
	w.Header().Del("Content-Disposition")
	writeJSON(w, status, map[string]string{"error": message})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func timedCapture(action string, start func(io.Writer) error, stop func()) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		if query.Has("seconds") && query.Get("seconds") == "" {
			writeError(w, http.StatusBadRequest, "seconds must be an integer between 1 and 3600")
			return
		}
		seconds, err := durationSeconds(action, query.Get("seconds"))
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if r.Context().Err() != nil {
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", path.Base(r.URL.Path)))
		if err := start(w); err != nil {
			writeError(w, http.StatusConflict, fmt.Sprintf("start %s capture: %v", action, err))
			return
		}
		defer stop()
		timer := time.NewTimer(time.Duration(seconds) * time.Second)
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-r.Context().Done():
		}
	}
}

func writeProfile(w http.ResponseWriter, r *http.Request, name string, delta http.Handler) {
	query := r.URL.Query()
	if query.Has("seconds") {
		if delta == nil {
			writeError(w, http.StatusBadRequest, "interval capture is unavailable for "+name)
			return
		}
		if query.Get("seconds") == "" {
			writeError(w, http.StatusBadRequest, "seconds must be an integer between 1 and 3600")
			return
		}
		if _, err := durationSeconds(name, query.Get("seconds")); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		delta.ServeHTTP(w, r)
		return
	}
	debug, err := strconv.Atoi(query.Get("debug"))
	if query.Has("debug") && (err != nil || debug < 0) {
		writeError(w, http.StatusBadRequest, "debug must be a non-negative integer")
		return
	}
	if name == "heap" && query.Get("gc") == "1" {
		runtime.GC()
	}
	profile := pprof.Lookup(name)
	if profile == nil {
		http.NotFound(w, r)
		return
	}
	if debug > 0 {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	} else {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name))
	}
	_ = profile.WriteTo(w, debug)
}

func symbols(w http.ResponseWriter, r *http.Request) {
	counters := r.URL.RawQuery
	if r.Method == http.MethodPost {
		data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
		if err != nil {
			writeError(w, http.StatusBadRequest, "read program counters: "+err.Error())
			return
		}
		counters = string(data)
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	fmt.Fprintln(w, "num_symbols: 1")
	for _, item := range strings.Split(counters, "+") {
		pc, err := strconv.ParseUint(item, 0, 64)
		if err != nil || pc == 0 {
			continue
		}
		if function := runtime.FuncForPC(uintptr(pc)); function != nil {
			fmt.Fprintf(w, "%#x %s\n", pc, function.Name())
		}
	}
}
