package worktree

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// TestFetchErrorKeepsTheCLIFlagOutOfReason pins the split a non-CLI caller
// relies on: the error sentence names the flag a terminal user can pass, while
// Reason carries the same fact without it.
func TestFetchErrorKeepsTheCLIFlagOutOfReason(t *testing.T) {
	err := &FetchError{Reason: fetchFailureReason(context.DeadlineExceeded, "origin", "master", 60*time.Second)}
	if err.Reason != "git fetch origin master timed out after 1m0s" {
		t.Fatalf("Reason = %q", err.Reason)
	}
	if strings.Contains(err.Reason, "--fetch-timeout") {
		t.Fatalf("Reason %q must not name a CLI flag", err.Reason)
	}
	if !strings.Contains(err.Error(), "--fetch-timeout") {
		t.Fatalf("Error() %q should keep the CLI hint", err.Error())
	}
	var target *FetchError
	if !errors.As(error(err), &target) {
		t.Fatal("errors.As should find the FetchError")
	}
	if target.Reason != err.Reason {
		t.Fatalf("errors.As Reason = %q", target.Reason)
	}
}
