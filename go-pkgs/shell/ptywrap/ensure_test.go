package ptywrap

import "testing"

func TestEnsureShellReusesLiveSessionByName(t *testing.T) {
	m := NewManager()
	defer m.Close()

	first, err := m.EnsureShell("terminal:1@~", "")
	if err != nil {
		t.Fatalf("first ensure: %v", err)
	}
	if first.ID == "" {
		t.Fatal("first ensure returned no id")
	}
	second, err := m.EnsureShell("terminal:1@~", "")
	if err != nil {
		t.Fatalf("second ensure: %v", err)
	}
	if second.ID != first.ID {
		t.Fatalf("ensure created a second shell: %q != %q", second.ID, first.ID)
	}
	if sessions := m.ListSessions(); len(sessions) != 1 || sessions[0].ID != first.ID {
		t.Fatalf("list = %+v", sessions)
	}

	m.Remove(first.ID)
	third, err := m.EnsureShell("terminal:1@~", "")
	if err != nil {
		t.Fatalf("ensure after remove: %v", err)
	}
	if third.ID == first.ID {
		t.Fatalf("ensure resurrected the deleted id %q", third.ID)
	}
}
