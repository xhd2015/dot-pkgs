package pprof

import (
	"context"
	"sync/atomic"
)

// MemorySwitch is an in-memory storage policy. Its zero value is disabled.
type MemorySwitch struct {
	enabled atomic.Bool
}

// NewMemorySwitch returns an independent in-memory switch with the given state.
func NewMemorySwitch(enabled bool) *MemorySwitch {
	s := new(MemorySwitch)
	s.enabled.Store(enabled)
	return s
}

// Enabled returns the current state.
func (s *MemorySwitch) Enabled(context.Context) (bool, error) {
	return s.enabled.Load(), nil
}

// SetEnabled replaces the current state.
func (s *MemorySwitch) SetEnabled(_ context.Context, enabled bool) error {
	s.enabled.Store(enabled)
	return nil
}
