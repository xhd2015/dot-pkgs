package cmd

import "context"

// RunPty executes spec on a pseudo-terminal and copies its output to the
// configured sinks. It is the exported runner for callers that keep their own
// machine-door policy but share this pty implementation.
func RunPty(ctx context.Context, spec RunSpec) error {
	return runPty(ctx, spec)
}
