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

// There is no coarser floor: once the tree has been quiet, the run happens, however
// recently the previous one finished.
func TestGateHasNoCoarserFloor(t *testing.T) {
	g := Gate{Quiet: 30 * time.Second}
	g.Changed(t0)
	if due, _ := g.Due(t0.Add(30 * time.Second)); !due {
		t.Fatalf("the first change is due after its quiet window")
	}
	g.Ran()
	g.Changed(t0.Add(35 * time.Second))
	if due, _ := g.Due(t0.Add(65 * time.Second)); !due {
		t.Fatalf("a second change 65s after the first must be due on its own quiet window")
	}
}

func TestGateRejectsAnEmptyGate(t *testing.T) {
	g := Gate{}
	if due, _ := g.Due(t0); due {
		t.Fatalf("nothing changed, nothing to run")
	}
	g.Changed(t0)
	if due, _ := g.Due(t0); !due {
		t.Fatalf("with no quiet window a change is due immediately")
	}
}

func TestGateForgetsPendingChangesOnceRun(t *testing.T) {
	g := Gate{Quiet: time.Second}
	g.Changed(t0)
	g.Ran()
	if pending, _ := g.Pending(); pending {
		t.Fatalf("a run consumes the changes it ran for")
	}
	if due, _ := g.Due(t0.Add(time.Hour)); due {
		t.Fatalf("a failed or slow run must not be retried without a new change")
	}
}
