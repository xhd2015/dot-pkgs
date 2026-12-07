package ptywrap

import (
	"fmt"
	"sync"
	"testing"
)

func TestIsPlaceholderName(t *testing.T) {
	cases := map[string]bool{
		"":                true,
		"Terminal":        true,
		"Terminal 1":      true,
		"Terminal 12":     true,
		" Terminal 3 ":    true,
		"Terminal 1 (2)":  false,
		"SSH Connection":  false,
		"ssh host":        false,
		"my terminal":     false,
		"Terminal copy":   false,
		"Terminal 0d":     false,
	}
	for name, want := range cases {
		if got := isPlaceholderName(name); got != want {
			t.Errorf("isPlaceholderName(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestNextTerminalNameLockedFillsLowestFreeSlot(t *testing.T) {
	build := func(names ...string) map[string]*session {
		m := make(map[string]*session, len(names))
		for i, n := range names {
			m[fmt.Sprintf("session-%d", i+1)] = &session{name: n}
		}
		return m
	}
	if got := nextTerminalNameLocked(build()); got != "Terminal 1" {
		t.Fatalf("empty manager = %q, want Terminal 1", got)
	}
	if got := nextTerminalNameLocked(build("Terminal 1", "Terminal 2")); got != "Terminal 3" {
		t.Fatalf("dense set = %q, want Terminal 3", got)
	}
	// A deleted slot is reusable: names stay dense rather than monotonic.
	if got := nextTerminalNameLocked(build("Terminal 1", "Terminal 3")); got != "Terminal 2" {
		t.Fatalf("gapped set = %q, want Terminal 2", got)
	}
	// Explicitly named sessions must not block the Terminal N sequence.
	if got := nextTerminalNameLocked(build("SSH Connection", "ssh host")); got != "Terminal 1" {
		t.Fatalf("non-placeholder names = %q, want Terminal 1", got)
	}
}

// TestConcurrentCreatesGetDistinctNames is the production regression: the name
// used to be picked outside the insert lock, so parallel creates all read the
// same name set and landed on one "Terminal N".
func TestConcurrentCreatesGetDistinctNames(t *testing.T) {
	m := NewManager()
	defer m.Close()

	const n = 8
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			// Empty name is the placeholder the web client sends.
			if _, err := m.CreateCommand("", t.TempDir(), []string{"/bin/sh", "-c", "exit 0"}); err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent create failed: %v", err)
	}

	sessions := m.listPaginated(1, 100).Sessions
	if len(sessions) != n {
		t.Fatalf("got %d sessions, want %d", len(sessions), n)
	}
	seen := map[string]bool{}
	for _, s := range sessions {
		if seen[s.Name] {
			t.Fatalf("duplicate session name %q in %v", s.Name, namesOf(sessions))
		}
		seen[s.Name] = true
	}
	for i := 1; i <= n; i++ {
		if want := fmt.Sprintf("Terminal %d", i); !seen[want] {
			t.Fatalf("missing %q in %v", want, namesOf(sessions))
		}
	}
}

func TestExplicitNamesAreKeptVerbatim(t *testing.T) {
	m := NewManager()
	defer m.Close()
	for _, name := range []string{"SSH Connection", "ssh host", "Terminal 1 (2)"} {
		if _, err := m.CreateCommand(name, t.TempDir(), []string{"/bin/sh", "-c", "exit 0"}); err != nil {
			t.Fatalf("create %q: %v", name, err)
		}
	}
	got := map[string]bool{}
	for _, s := range m.listPaginated(1, 100).Sessions {
		got[s.Name] = true
	}
	for _, name := range []string{"SSH Connection", "ssh host", "Terminal 1 (2)"} {
		if !got[name] {
			t.Fatalf("explicit name %q was rewritten; got %v", name, got)
		}
	}
}

func namesOf(sessions []SessionInfo) []string {
	out := make([]string, len(sessions))
	for i, s := range sessions {
		out[i] = s.Name
	}
	return out
}
