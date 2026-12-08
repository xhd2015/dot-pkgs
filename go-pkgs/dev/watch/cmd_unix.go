//go:build unix

package watch

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"syscall"
	"time"
)

// Cmd is the common Runner: it executes Argv in a directory, in its own process group, so
// the whole tree of child processes it spawns can be stopped together when the watcher is
// interrupted. A build is never just one process.
type Cmd struct {
	Dir    string
	Argv   []string
	Env    []string
	Stdout io.Writer
	Stderr io.Writer
	// Interrupt sends SIGINT first instead of SIGTERM, for commands that clean up on it.
	Interrupt bool
	// KillDelay is how long the group gets to exit before SIGKILL. Default 2s.
	KillDelay time.Duration
}

// Run implements Runner.
func (c *Cmd) Run(ctx context.Context, _ Event) error {
	if len(c.Argv) == 0 {
		return errors.New("watch: empty command")
	}
	cmd := exec.Command(c.Argv[0], c.Argv[1:]...)
	cmd.Dir = c.Dir
	cmd.Env = append(os.Environ(), c.Env...)
	cmd.Stdout, cmd.Stderr = c.Stdout, c.Stderr
	// Its own group: Ctrl-C and cancellation must reach the builds it starts, not just the
	// shell of a command like `go run`.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("watch: start %s: %w", c.Argv[0], err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	select {
	case err := <-done:
		return err
	case <-ctx.Done():
	}

	first := syscall.SIGTERM
	if c.Interrupt {
		first = syscall.SIGINT
	}
	_ = syscall.Kill(-cmd.Process.Pid, first)
	delay := c.KillDelay
	if delay <= 0 {
		delay = 2 * time.Second
	}
	select {
	case <-done:
		return ctx.Err()
	case <-time.After(delay):
	}
	// Something in the group ignored the polite signal; the whole group goes.
	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	<-done
	return ctx.Err()
}
