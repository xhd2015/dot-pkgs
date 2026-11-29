// Package git reports whether a usable Git exists on this machine and asks
// macOS to install the one it ships.
//
// On a Mac without Xcode or the Command Line Tools, /usr/bin/git exists and is
// executable — it is a shell that re-execs the developer toolchain. Two rules
// follow, and both are the reason this package exists:
//
//   - Existence of /usr/bin/git proves nothing. Only `xcode-select -p` naming a
//     directory that actually holds a git binary does. Path discovery that
//     stops at LookPath("git") reports "installed" on a machine that has none.
//   - Running that shell to find out is not a read. It triggers the macOS
//     install dialog, so a probe that execs git turns every background poll
//     into a popup. Probe therefore stats only, and execs a binary solely after
//     it has established that the binary is real.
//
// A developer directory is not the only way to have Git: an engineer may have
// Homebrew's git and no Command Line Tools at all. Probe falls back to PATH, but
// only accepts a hit that is not the shim, so the fallback cannot revive the
// popup it exists to avoid.
//
// Install has one more trap: `xcode-select --install` exits 1 when the tools are
// already installed, with the news on stderr. Reading the exit code alone turns
// "already fine" into a failure, so Install classifies the message, not the
// status.
package git

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/xhd2015/dot-pkgs/go-pkgs/shell/binaryversion"
	"github.com/xhd2015/dot-pkgs/go-pkgs/shell/lookpath"
)

// xcodeSelectPath is the absolute location of the developer-directory tool. It
// is asked by path rather than by name so a PATH prepended with a shim cannot
// answer for the system.
const xcodeSelectPath = "/usr/bin/xcode-select"

// shimPath is the Apple shell that re-execs the developer toolchain. It must
// never be executed by a probe: doing so is what opens the install dialog.
const shimPath = "/usr/bin/git"

// Reason says why Git is unusable. It drives user-facing copy, so it names what
// the user is missing ("no developer tools"), not what the probe did.
type Reason string

const (
	// ReasonNone means Git is usable.
	ReasonNone Reason = ""

	// ReasonNoDeveloperDir means the machine never selected a developer
	// directory: `xcode-select -p` fails. The usual fresh-Mac state.
	ReasonNoDeveloperDir Reason = "no_developer_dir"

	// ReasonStaleDir means a directory was selected but is gone — for example
	// Xcode was deleted after being chosen, or DEVELOPER_DIR points at a path
	// that no longer exists.
	ReasonStaleDir Reason = "stale_developer_dir"

	// ReasonDirNoGit means the selected directory exists but holds no
	// executable git at usr/bin/git.
	ReasonDirNoGit Reason = "developer_dir_no_git"

	// ReasonNotDarwin means this host is not macOS, so the Command Line Tools
	// question does not apply.
	ReasonNotDarwin Reason = "not_darwin"
)

// Status is the answer to "can this machine run git, and if not, what is
// missing".
type Status struct {
	// Installed is true when a git binary was found and answered --version.
	Installed bool
	// Detail is the absolute binary path, ready to render as the value column
	// of a checklist row. Empty when Installed is false.
	Detail string
	// Version is the parsed X.Y.Z. Empty when Installed is false.
	Version string
	// DeveloperDir is whatever `xcode-select -p` printed. Kept even when it is
	// stale, because that path is what the user must repair.
	DeveloperDir string
	// Reason explains a missing Git. ReasonNone when Installed is true.
	Reason Reason
}

// ProbeOpts configures Probe. Every field is injectable so tests never touch
// the real developer toolchain.
type ProbeOpts struct {
	// GOOS overrides runtime.GOOS; empty means the real one.
	GOOS string
	// RunXcodeSelect runs `/usr/bin/xcode-select` with args and returns
	// combined stdout. nil runs the real tool.
	RunXcodeSelect func(ctx context.Context, args ...string) (string, error)
	// DirExists reports whether a developer directory is present. nil → os.Stat.
	DirExists func(path string) bool
	// IsExecutable reports whether a path is a runnable file. nil →
	// lookpath.IsExecutable.
	IsExecutable func(path string) bool
	// RunVersion runs the binary with --version and returns its stdout. nil →
	// exec the binary. Only called once a real binary is established.
	RunVersion func(ctx context.Context, bin string) (string, error)
	// LookPath resolves a bare name on PATH. nil → exec.LookPath. Used only as
	// the Homebrew fallback when no developer directory exists.
	LookPath func(name string) (string, error)
	// Timeout bounds the two child processes. Zero → 10s.
	Timeout time.Duration
}

// Probe reports whether this machine has a usable Git.
//
// It never executes /usr/bin/git on a machine whose developer directory is
// missing or bogus: that shell would open the macOS install dialog.
func Probe(ctx context.Context, opts ProbeOpts) Status {
	if goos(opts.GOOS) != "darwin" {
		return Status{Reason: ReasonNotDarwin}
	}

	dir := strings.TrimSpace(runXcodeSelect(ctx, opts, "-p"))
	if dir == "" {
		// No developer directory selected: never installed, or reset. A git that
		// came from somewhere else (Homebrew, MacPorts) still counts — but only
		// if it is not the shim.
		if st, ok := probePathFallback(ctx, opts); ok {
			return st
		}
		return Status{Reason: ReasonNoDeveloperDir}
	}

	if !dirExists(opts, dir) {
		if st, ok := probePathFallback(ctx, opts); ok {
			return st
		}
		return Status{DeveloperDir: dir, Reason: ReasonStaleDir}
	}

	bin := filepath.Join(dir, "usr", "bin", "git")
	if !isExecutable(opts, bin) {
		return Status{DeveloperDir: dir, Reason: ReasonDirNoGit}
	}

	// Only now is it safe to spawn: this path is a real binary, not the shim.
	raw, err := runVersion(ctx, opts, bin)
	if err != nil {
		// Present but broken (truncated install, wrong architecture). Report it
		// as a missing tool: the user's remedy is the same reinstall.
		return Status{DeveloperDir: dir, Reason: ReasonDirNoGit}
	}
	version, err := binaryversion.ParseSemver(raw)
	if err != nil {
		return Status{DeveloperDir: dir, Reason: ReasonDirNoGit}
	}
	return Status{
		Installed:    true,
		Detail:       bin,
		Version:      version,
		DeveloperDir: dir,
	}
}

// probePathFallback accepts a PATH git when it is a real binary, which covers a
// machine whose only Git came from a package manager. The shim is rejected
// rather than probed, since probing it opens the install dialog.
func probePathFallback(ctx context.Context, opts ProbeOpts) (Status, bool) {
	path, err := lookPathFn(opts)("git")
	if err != nil || strings.TrimSpace(path) == "" {
		return Status{}, false
	}
	path = filepath.Clean(path)
	if path == shimPath {
		return Status{}, false
	}
	// A PATH entry that resolves through the shim (a symlink into it) is equally
	// unsafe.
	if resolved, err := filepath.EvalSymlinks(path); err == nil && filepath.Clean(resolved) == shimPath {
		return Status{}, false
	}
	if !isExecutable(opts, path) {
		return Status{}, false
	}
	raw, err := runVersion(ctx, opts, path)
	if err != nil {
		return Status{}, false
	}
	version, err := binaryversion.ParseSemver(raw)
	if err != nil {
		return Status{}, false
	}
	return Status{Installed: true, Detail: path, Version: version}, true
}

// Advice returns the one sentence a non-technical reader needs for a Reason:
// what is missing, phrased so it can sit under a checklist row. Empty for
// ReasonNone.
func (r Reason) Advice() string {
	switch r {
	case ReasonNoDeveloperDir:
		return "macOS installs Git as “Command Line Tools”."
	case ReasonStaleDir:
		return "Developer tools path is stale. Reinstall Command Line Tools."
	case ReasonDirNoGit:
		return "Command Line Tools are incomplete. Reinstall them."
	case ReasonNotDarwin:
		return "Command Line Tools are a macOS install."
	default:
		return ""
	}
}

// ShortLabel is the terse status token for a table cell.
func (r Reason) ShortLabel() string {
	switch r {
	case ReasonNone:
		return "installed"
	case ReasonNoDeveloperDir, ReasonStaleDir, ReasonDirNoGit:
		return "missing"
	case ReasonNotDarwin:
		return "n/a"
	default:
		return string(r)
	}
}

// Caption is the "{abs} {version}" line the other checklist rows use for a
// present tool. It keeps the git row reading as part of the same table instead
// of in a format of its own.
func (s Status) Caption() string {
	if !s.Installed {
		return ""
	}
	if s.Version == "" {
		return s.Detail
	}
	if s.Detail == "" {
		return s.Version
	}
	return s.Detail + " " + s.Version
}

func goos(override string) string {
	if v := strings.TrimSpace(override); v != "" {
		return v
	}
	return runtime.GOOS
}

func dirExists(opts ProbeOpts, path string) bool {
	if opts.DirExists != nil {
		return opts.DirExists(path)
	}
	fi, err := os.Stat(path)
	return err == nil && fi.IsDir()
}

func isExecutable(opts ProbeOpts, path string) bool {
	if opts.IsExecutable != nil {
		return opts.IsExecutable(path)
	}
	return lookpath.IsExecutable(path)
}

func lookPathFn(opts ProbeOpts) func(string) (string, error) {
	if opts.LookPath != nil {
		return opts.LookPath
	}
	return exec.LookPath
}

func runXcodeSelect(ctx context.Context, opts ProbeOpts, args ...string) string {
	run := opts.RunXcodeSelect
	if run == nil {
		run = execXcodeSelect
	}
	out, err := run(ctx, args...)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

func execXcodeSelect(ctx context.Context, args ...string) (string, error) {
	cctx, cancel := context.WithTimeout(ctx, defaultTimeout)
	defer cancel()
	out, err := exec.CommandContext(cctx, xcodeSelectPath, args...).Output()
	return string(out), err
}

func runVersion(ctx context.Context, opts ProbeOpts, bin string) (string, error) {
	if opts.RunVersion != nil {
		return opts.RunVersion(ctx, bin)
	}
	cctx, cancel := context.WithTimeout(ctx, timeoutOf(opts.Timeout))
	defer cancel()
	out, err := exec.CommandContext(cctx, bin, "--version").Output()
	if err != nil {
		return "", fmt.Errorf("git --version: %w", err)
	}
	return string(out), nil
}

// defaultTimeout bounds one child process when the caller sets no Timeout.
const defaultTimeout = 10 * time.Second

func timeoutOf(d time.Duration) time.Duration {
	if d > 0 {
		return d
	}
	return defaultTimeout
}

// missingMarkers are the phrases a failed git spawn prints when the reason is
// "there is no toolchain", not "git said no".
//
// The distinction matters because it changes who can fix it: this class needs the
// Command Line Tools installed, while everything else a git error usually means
// (bad ref, auth, network) needs a different remedy. Reporting a missing
// toolchain as an authentication problem sends the user down the wrong path.
var missingMarkers = []string{
	"xcrun: error",
	"missing develop", // "missing DEVELOPER_DIR path"
	"no developer tools were found",
	"active developer directory", // "unable to get active developer directory"
	"command line tools",         // "Command Line Tools are not installed"
}

// IsMissingToolchain reports whether a git error was caused by the machine
// having no usable toolchain rather than by git itself.
//
// Note the marker list is deliberately narrow: it matches what the Apple shim
// and xcode-select print. A generic "command not found" is NOT treated as a
// toolchain problem, because a PATH with no git at all is a different failure
// with a different fix.
func IsMissingToolchain(err error) bool {
	if err == nil {
		return false
	}
	return LooksLikeMissingToolchain(err.Error())
}

// LooksLikeMissingToolchain is IsMissingToolchain for callers that only kept the
// message (EnsureSplCLIRepo returns a warning string, not an error).
func LooksLikeMissingToolchain(msg string) bool {
	lower := strings.ToLower(msg)
	for _, marker := range missingMarkers {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}
