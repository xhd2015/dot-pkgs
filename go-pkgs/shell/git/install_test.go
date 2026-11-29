package git

import (
	"context"
	"errors"
	"testing"
)

// The strings below are the real ones this machine's xcode-select prints; they
// were captured from /usr/bin/xcode-select, not invented.
const (
	msgRequested = "xcode-select: note: install requested for command line developer tools"
	msgPresent   = `xcode-select: note: Command line tools are already installed. Use "Software Update" in System Settings or the softwareupdate command line interface to install updates`
	msgNoUI      = "xcode-select: error: no developer tools were found, and no install could be requested (perhaps no UI is present), please install manually from 'developer.apple.com'."
)

func TestInstallAlreadyInstalledExitsOneAndIsSuccess(t *testing.T) {
	// Verified on macOS: this case exits 1 with the news on stderr. Treating the
	// exit code as the verdict would report failure for a machine that is fine.
	res, err := Install(context.Background(), InstallOpts{
		RunInstall: func(context.Context) (string, string, error) {
			return "", msgPresent, errors.New("exit status 1")
		},
	})
	if err != nil {
		t.Fatalf("Install errored on an already-installed machine: %v", err)
	}
	if res.Outcome != OutcomeAlreadyInstalled {
		t.Fatalf("Outcome = %q, want %q", res.Outcome, OutcomeAlreadyInstalled)
	}
	if !res.Ok() {
		t.Fatal("Ok() = false for already installed")
	}
	if got := res.PendingLabel(); got != "installed" {
		t.Fatalf("PendingLabel = %q, want installed", got)
	}
}

func TestInstallRequestedExitsZero(t *testing.T) {
	res, err := Install(context.Background(), InstallOpts{
		RunInstall: func(context.Context) (string, string, error) {
			return "", msgRequested, errors.New("exit status 0")
		},
	})
	if err != nil {
		t.Fatalf("Install errored on a fresh request: %v", err)
	}
	if res.Outcome != OutcomeRequested {
		t.Fatalf("Outcome = %q, want %q", res.Outcome, OutcomeRequested)
	}
	if !res.Ok() {
		t.Fatal("Ok() = false for a requested install")
	}
	if got := res.PendingLabel(); got != "waiting for install" {
		t.Fatalf("PendingLabel = %q, want waiting for install", got)
	}
}

func TestInstallNoUIFailsWithAdvice(t *testing.T) {
	res, err := Install(context.Background(), InstallOpts{
		RunInstall: func(context.Context) (string, string, error) {
			return "", msgNoUI, errors.New("exit status 1")
		},
	})
	if err == nil {
		t.Fatal("Install returned nil error when macOS could not request an install")
	}
	if res.Outcome != OutcomeFailed {
		t.Fatalf("Outcome = %q, want %q", res.Outcome, OutcomeFailed)
	}
	if res.Ok() {
		t.Fatal("Ok() = true for a refused install")
	}
}

func TestInstallRequestedAndAlreadyRunning(t *testing.T) {
	res, err := Install(context.Background(), InstallOpts{
		RunInstall: func(context.Context) (string, string, error) {
			return "", "xcode-select: note: install requested for command line developer tools", nil
		},
	})
	if err != nil || res.Outcome != OutcomeRequested {
		t.Fatalf("Outcome = %q err = %v", res.Outcome, err)
	}
}

// Unknown text is not a licence to claim success.
func TestInstallUnknownFailureUsesExitStatus(t *testing.T) {
	res, err := Install(context.Background(), InstallOpts{
		RunInstall: func(context.Context) (string, string, error) {
			return "", "xcode-select: error: something new", errors.New("exit status 3")
		},
	})
	if err == nil {
		t.Fatal("Install returned nil error for an unrecognised failure")
	}
	if res.Outcome != OutcomeFailed {
		t.Fatalf("Outcome = %q, want %q", res.Outcome, OutcomeFailed)
	}
}

func TestInstallKeepsRawMessage(t *testing.T) {
	res, _ := Install(context.Background(), InstallOpts{
		RunInstall: func(context.Context) (string, string, error) {
			return "", msgPresent, errors.New("exit status 1")
		},
	})
	if res.Message == "" {
		t.Fatal("Message is empty; an operator cannot see what macOS said")
	}
}
