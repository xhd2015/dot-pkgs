package watch

import (
	"testing"
	"time"
)

var t0 = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

func TestGateWaitsForAQuietWindow(t *testing.T) {
	g := Gate{Quiet: 30 * time.Second}
	g.Changed(t0)

	if due, _ := g.Due(t0.Add(29 * time.Second)); due {
		t.Fatalf("a change 29s old must not be due yet")
	}
	if due, wait := g.Due(t0.Add(20 * time.Second)); due || wait != 10*time.Second {
		t.Fatalf("due=%v wait=%s, want false and 10s", due, wait)
	}
	if due, _ := g.Due(t0.Add(30 * time.Second)); !due {
		t.Fatalf("30s of quiet must make the change due")
	}
}

func TestGateQuietWindowRestartsOnEveryChange(t *testing.T) {
	g := Gate{Quiet: 30 * time.Second}
	g.Changed(t0)
	g.Changed(t0.Add(10 * time.Second))
	g.Changed(t0.Add(39 * time.Second))

	if due, _ := g.Due(t0.Add(40 * time.Second)); due {
		t.Fatalf("a change 1s old must not be due")
	}
	if due, _ := g.Due(t0.Add(69 * time.Second)); !due {
		t.Fatalf("the last change plus the quiet window must be due")
	}
}

func TestGateHoldsTheMinimumInterval(t *testing.T) {
	g := Gate{MinInterval: 5 * time.Minute}
	g.Changed(t0)
	if due, _ := g.Due(t0); !due {
		t.Fatalf("the first change is due: no run has happened yet")
	}
	g.Ran(t0.Add(40 * time.Second))

	g.Changed(t0.Add(time.Minute))
	due, wait := g.Due(t0.Add(90 * time.Second))
	if due {
		t.Fatalf("a second run 50s after the first must be held")
	}
	if wait != 4*time.Minute+10*time.Second {
		t.Fatalf("wait = %s, want 4m10s (5m after the run ended)", wait)
	}
	if due, _ := g.Due(t0.Add(5*time.Minute + 40*time.Second)); !due {
		t.Fatalf("5m after the previous run ended must be due")
	}
}

func TestGateWaitsForWhicheverComesLast(t *testing.T) {
	// The interval gate is far away when the change arrives; the quiet window is what the
	// caller actually waits for, and a later change moves that window, never the gate.
	g := Gate{Quiet: 30 * time.Second, MinInterval: 5 * time.Minute}
	g.Ran(t0)
	g.Changed(t0.Add(time.Minute))

	due, wait := g.Due(t0.Add(2 * time.Minute))
	if due || wait != 3*time.Minute {
		t.Fatalf("due=%v wait=%s, want the interval gate to win (3m)", due, wait)
	}
	g.Changed(t0.Add(2 * time.Minute)) // still gated; only the quiet window moves
	if due, wait := g.Due(t0.Add(4*time.Minute + 30*time.Second)); due || wait != 30*time.Second {
		t.Fatalf("due=%v wait=%s, want the gate to stay at 5m", due, wait)
	}
	if due, _ := g.Due(t0.Add(5 * time.Minute)); !due {
		t.Fatalf("the run must start as soon as the last change is quiet and the gate opens")
	}
}

func TestGateRejectsAnEmptyGate(t *testing.T) {
	g := Gate{}
	if due, _ := g.Due(t0); due {
		t.Fatalf("nothing changed, nothing to run")
	}
	g.Changed(t0)
	if due, _ := g.Due(t0); !due {
		t.Fatalf("with no quiet window and no interval, a change is due immediately")
	}
}

func TestGateForgetsPendingChangesOnceRun(t *testing.T) {
	g := Gate{Quiet: time.Second}
	g.Changed(t0)
	g.Ran(t0.Add(time.Second))
	if pending, _ := g.Pending(); pending {
		t.Fatalf("a run consumes the changes it ran for")
	}
	if due, _ := g.Due(t0.Add(time.Hour)); due {
		t.Fatalf("a failed or slow run must not be retried without a new change")
	}
}
