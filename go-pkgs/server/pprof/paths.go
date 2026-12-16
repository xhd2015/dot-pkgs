// Package pprof serves and downloads Go runtime diagnostics using caller-owned
// routes and switch storage.
package pprof

import (
	"fmt"
	"path"
	"strconv"
	"strings"
)

const (
	// DefaultAPIPrefix is the prefix of the switch endpoint.
	DefaultAPIPrefix = "/api"
	// DefaultProfilePrefix is the prefix of the capture endpoints.
	DefaultProfilePrefix = "/debug/pprof"
)

// Paths sets prefixes relative to the mux or the client's base URL.
type Paths struct {
	APIPrefix     string
	ProfilePrefix string
}

// ControlPath returns the path of the switch endpoint.
func (p Paths) ControlPath() string {
	if p.APIPrefix == "" {
		return DefaultAPIPrefix + "/pprof"
	}
	return strings.TrimRight(p.APIPrefix, "/") + "/pprof"
}

// CapturePath returns the path of an HTTP profile name.
func (p Paths) CapturePath(name string) string {
	prefix := p.ProfilePrefix
	if prefix == "" {
		prefix = DefaultProfilePrefix
	}
	return strings.TrimRight(prefix, "/") + "/" + name
}

// Matches reports whether a path belongs to the switch or capture endpoints.
func (p Paths) Matches(requestPath string) bool {
	base := p.CapturePath("")
	return requestPath == p.ControlPath() || requestPath == strings.TrimSuffix(base, "/") ||
		strings.HasPrefix(requestPath, base)
}

func (p Paths) validate() error {
	for _, prefix := range []string{p.APIPrefix, p.ProfilePrefix} {
		if prefix == "" {
			continue
		}
		if prefix == "/" || !strings.HasPrefix(prefix, "/") ||
			path.Clean(prefix) != strings.TrimSuffix(prefix, "/") ||
			strings.ContainsAny(prefix, "{}?#%\\ \t\r\n") {
			return fmt.Errorf("invalid pprof prefix %q", prefix)
		}
	}
	if strings.HasPrefix(p.ControlPath(), p.CapturePath("")) || p.ControlPath()+"/" == p.CapturePath("") {
		return fmt.Errorf("pprof switch overlaps the capture prefix")
	}
	return nil
}

func profiles() []string {
	return []string{"heap", "allocs", "goroutine", "block", "mutex", "threadcreate"}
}

// Actions returns the supported CLI actions in display order.
func Actions() []string {
	actions := append([]string{"status", "enable", "disable"}, profiles()...)
	return append(actions, "cpu", "trace", "cmdline")
}

// Timed reports whether an action accepts a capture duration.
func Timed(action string) bool {
	return action == "cpu" || action == "trace" || isMemoryProfile(action)
}

func isMemoryProfile(action string) bool { return action == "heap" || action == "allocs" }

// WritesFile reports whether a supported action produces a profile file.
func WritesFile(action string) bool {
	switch action {
	case "status", "enable", "disable", "cmdline":
		return false
	default:
		return true
	}
}

func durationSeconds(action, seconds string) (int, error) {
	if seconds == "" {
		if action == "trace" {
			return 1, nil
		}
		return 30, nil
	}
	n, err := strconv.Atoi(seconds)
	if err != nil || n < 1 || n > 3600 {
		return 0, fmt.Errorf("seconds must be an integer between 1 and 3600")
	}
	return n, nil
}
