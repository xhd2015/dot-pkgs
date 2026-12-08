//go:build !unix

package watch

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"time"
)

// Cmd is the common Runner. This build has no process groups, so interrupting stops the
// command itself; a platform without them is not a supported target for long builds.
type Cmd struct {
	Dir       string
	Argv      []string
	Env       []string
	Stdout    io.Writer
	Stderr    io.Writer
	Interrupt bool
	KillDelay time.Duration
}

// Run implements Runner.
func (c *Cmd) Run(ctx context.Context, _ Event) error {
	if len(c.Argv) == 0 {
		return errors.New("watch: empty command")
	}
	cmd := exec.CommandContext(ctx, c.Argv[0], c.Argv[1:]...)
	cmd.Dir = c.Dir
	cmd.Env = append(os.Environ(), c.Env...)
	cmd.Stdout, cmd.Stderr = c.Stdout, c.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("watch: run %s: %w", c.Argv[0], err)
	}
	return nil
}
