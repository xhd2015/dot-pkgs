package git

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
)

// Outcome is what one `xcode-select --install` attempt achieved.
//
// The three cases are not distinguishable by exit status, which is why this is
// a type and not a bool: macOS answers "just requested" with 0 and "already
// installed" with 1, both on stderr.
type Outcome string

const (
	// OutcomeRequested means macOS accepted the request and owns the download
	// from here. The tools may already have been present or mid-install.
	OutcomeRequested Outcome = "requested"

	// OutcomeAlreadyInstalled means the tools were already there — nothing to
	// do, and nothing to wait for.
	OutcomeAlreadyInstalled Outcome = "already_installed"

	// OutcomeFailed means macOS refused and no install is running. The usual
	// cause is a session with no UI to show the dialog, so the remedy is a
	// manual install rather than a retry.
	OutcomeFailed Outcome = "failed"
)

// InstallResult is the answer to "did clicking Install do anything".
type InstallResult struct {
	Outcome Outcome
	// Message is the raw xcode-select text, trimmed. It is kept so an operator
	// can see what macOS actually said; it is never parsed by callers.
	Message string
}

// Ok reports whether the request left the machine on a path to having git,
// either because it will arrive or because it is already here.
func (r InstallResult) Ok() bool {
	return r.Outcome == OutcomeRequested || r.Outcome == OutcomeAlreadyInstalled
}

// InstallOpts configures Install.
type InstallOpts struct {
	// RunInstall runs `/usr/bin/xcode-select --install` and returns combined
	// stdout and stderr separately. nil runs the real tool.
	//
	// stderr matters more than stdout here: macOS reports every outcome on
	// stderr, including the successful ones.
	RunInstall func(ctx context.Context) (stdout, stderr string, err error)
}

// Install asks macOS to install the Command Line Tools and returns at once.
//
// It never waits. The download is 5–15 minutes and its progress is not exposed
// to any process, so waiting here would block whatever called it. The caller
// decides how to notice completion — Probe again later is the whole contract.
func Install(ctx context.Context, opts InstallOpts) (InstallResult, error) {
	run := opts.RunInstall
	if run == nil {
		run = execInstall
	}
	stdout, stderr, err := run(ctx)
	msg := strings.TrimSpace(strings.Join([]string{stdout, stderr}, "\n"))
	msg = strings.TrimSpace(msg)

	result := InstallResult{Message: msg}
	switch {
	case containsAny(msg, "already installed"):
		// Exit status is 1 here. Classifying before consulting err is the point.
		result.Outcome = OutcomeAlreadyInstalled
		return result, nil
	case containsAny(msg, "install requested", "being installed", "already being installed"):
		result.Outcome = OutcomeRequested
		return result, nil
	case containsAny(msg, "no developer tools were found", "no install could be requested"):
		result.Outcome = OutcomeFailed
		return result, fmt.Errorf(
			"macOS cannot show the install dialog in this session; install the Command Line Tools from developer.apple.com")
	}

	// Unrecognised text: fall back to the exit status, but do not claim success
	// we cannot name.
	if err != nil {
		result.Outcome = OutcomeFailed
		return result, fmt.Errorf("xcode-select --install: %w", err)
	}
	result.Outcome = OutcomeRequested
	return result, nil
}

// PendingLabel is the status token shown while a request is outstanding. The
// row exists so a 15-minute wait does not read as a stuck install.
func (r InstallResult) PendingLabel() string {
	if r.Outcome == OutcomeAlreadyInstalled {
		return "installed"
	}
	return "waiting for install"
}

func execInstall(ctx context.Context) (stdout, stderr string, err error) {
	cctx, cancel := context.WithTimeout(ctx, defaultTimeout)
	defer cancel()
	cmd := exec.CommandContext(cctx, xcodeSelectPath, "--install")
	var out, errBuf strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	err = cmd.Run()
	return out.String(), errBuf.String(), err
}

func containsAny(s string, needles ...string) bool {
	lower := strings.ToLower(s)
	for _, n := range needles {
		if strings.Contains(lower, strings.ToLower(n)) {
			return true
		}
	}
	return false
}
