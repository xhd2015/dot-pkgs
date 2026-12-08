//go:build unix

package watch

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestCmdRunsAndCapturesOutput(t *testing.T) {
	var out, errOut bytes.Buffer
	c := &Cmd{Argv: []string{"sh", "-c", "echo hello"}, Stdout: &out, Stderr: &errOut}
	if err := c.Run(context.Background(), Event{}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if strings.TrimSpace(out.String()) != "hello" {
		t.Fatalf("stdout = %q, want hello", out.String())
	}
}

func TestCmdReportsAFailingCommand(t *testing.T) {
	var errOut bytes.Buffer
	c := &Cmd{Argv: []string{"sh", "-c", "echo nope >&2; exit 3"}, Stderr: &errOut}
	err := c.Run(context.Background(), Event{})
	if err == nil {
		t.Fatal("a non-zero exit must be an error")
	}
	if !strings.Contains(errOut.String(), "nope") {
		t.Fatalf("the command's stderr must pass through, got %q", errOut.String())
	}
}

func TestCmdRejectsAnEmptyCommand(t *testing.T) {
	if err := (&Cmd{}).Run(context.Background(), Event{}); err == nil {
		t.Fatal("an empty command must be rejected")
	}
}

// The command ignores SIGTERM and has a child that inherits that disposition, so only the
// group-wide SIGKILL escalation can stop it. If the watcher signalled just the shell, this
// test would hang until its deadline.
func TestCmdStopsTheWholeProcessGroup(t *testing.T) {
	c := &Cmd{
		Argv:      []string{"sh", "-c", "trap '' TERM; sleep 30 & wait"},
		KillDelay: 300 * time.Millisecond,
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- c.Run(ctx, Event{}) }()

	time.Sleep(200 * time.Millisecond) // let the shell and its child start
	start := time.Now()
	cancel()

	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
		if elapsed := time.Since(start); elapsed > 5*time.Second {
			t.Fatalf("the group took %s to stop", elapsed)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the process group survived cancellation")
	}
}
