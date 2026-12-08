package watch

import "time"

// Gate decides when a run may start. Two rules, both owned here so every watcher
// (install, regenerate, publish) debounces and throttles the same way:
//
//   - Quiet: the tree must have been still for this long after the last change, so a
//     burst of saves starts one run, not one run per save.
//   - MinInterval: runs must be at least this far apart, measured from the END of the
//     previous run. Measuring from the start would let a slow command finish and start
//     the next one immediately, which is the opposite of throttling.
//
// A change that arrives while the interval gate is holding does not move the gate: it only
// pushes the quiet window forward. Waiting is therefore always max(quiet end, interval gate).
type Gate struct {
	Quiet       time.Duration
	MinInterval time.Duration

	dirty      bool
	lastChange time.Time
	// lastRunEnd is the end of the previous run. The zero value is long before any real
	// clock, so the interval gate is satisfied until the first run happens.
	lastRunEnd time.Time
}

// Changed records that the tree differed from the previous scan at.
func (g *Gate) Changed(at time.Time) {
	g.dirty = true
	g.lastChange = at
}

// Due reports whether a run may start at now. When it may not, wait is how long the caller
// should sleep before asking again (0 when nothing is pending).
func (g *Gate) Due(now time.Time) (due bool, wait time.Duration) {
	if !g.dirty {
		return false, 0
	}
	next := g.lastChange.Add(g.Quiet)
	if g.MinInterval > 0 {
		if gate := g.lastRunEnd.Add(g.MinInterval); gate.After(next) {
			next = gate
		}
	}
	if !now.Before(next) {
		return true, 0
	}
	return false, next.Sub(now)
}

// Pending reports whether changes are waiting for a run, and when the last one was seen.
func (g *Gate) Pending() (pending bool, lastChange time.Time) {
	return g.dirty, g.lastChange
}

// Ran records the end of a run and clears the pending changes: the run was started for
// them, and a failure is not retried until something changes again.
func (g *Gate) Ran(end time.Time) {
	g.dirty = false
	g.lastRunEnd = end
}
