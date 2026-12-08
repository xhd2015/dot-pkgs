package watch

import "time"

// Gate decides when a run may start. Its single rule is that the tree has been quiet for
// Quiet after the last change, so a burst of saves starts one run instead of one run per
// save. There is no coarser rate limit on top: with a quiet window this size, a second
// limit only makes an install wait after the tree has already settled.
//
// A change that arrives while the window is open restarts it. That is the whole debounce:
// callers feed Changed, ask Due, and report back with Ran.
type Gate struct {
	Quiet time.Duration

	dirty      bool
	lastChange time.Time
}

// Changed records that something changed at.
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
	if !now.Before(next) {
		return true, 0
	}
	return false, next.Sub(now)
}

// Pending reports whether a change is waiting for a run, and when the last one was seen.
func (g *Gate) Pending() (pending bool, lastChange time.Time) {
	return g.dirty, g.lastChange
}

// Ran records that a run consumed the pending changes: a failure is not retried until
// something changes again.
func (g *Gate) Ran() {
	g.dirty = false
}
