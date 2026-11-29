package git

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// devDir materialises a developer directory containing an executable git.
func devDir(t *testing.T, executable bool) string {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "usr", "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(bin, "git")
	mode := os.FileMode(0o755)
	if !executable {
		mode = 0o644
	}
	if err := os.WriteFile(path, []byte("#!/bin/sh\necho 'git version 2.39.5'\n"), mode); err != nil {
		t.Fatal(err)
	}
	return dir
}

// noXcodeSelect is a RunXcodeSelect that always fails, like a fresh Mac.
func noXcodeSelect(context.Context, ...string) (string, error) {
	return "", errors.New("xcode-select: error: unable to get active developer directory")
}

// answerXcodeSelect returns dir and records every invocation.
func answerXcodeSelect(dir string, calls *[]string) func(context.Context, ...string) (string, error) {
	return func(_ context.Context, args ...string) (string, error) {
		*calls = append(*calls, strings.Join(args, " "))
		return dir + "\n", nil
	}
}

func TestProbeFreshMachineHasNoDeveloperDir(t *testing.T) {
	st := Probe(context.Background(), ProbeOpts{
		GOOS:           "darwin",
		RunXcodeSelect: noXcodeSelect,
		LookPath:       notOnPath,
	})
	if st.Installed {
		t.Fatalf("Installed = true on a machine with no developer directory")
	}
	if st.Reason != ReasonNoDeveloperDir {
		t.Fatalf("Reason = %q, want %q", st.Reason, ReasonNoDeveloperDir)
	}
	if got := st.Reason.Advice(); got == "" {
		t.Fatal("Advice() is empty; the row needs a sentence for a non-technical reader")
	}
}

func TestProbeStaleDeveloperDir(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "gone")
	st := Probe(context.Background(), ProbeOpts{
		GOOS:           "darwin",
		RunXcodeSelect: answerXcodeSelect(missing, new([]string)),
		LookPath:       notOnPath,
	})
	if st.Reason != ReasonStaleDir {
		t.Fatalf("Reason = %q, want %q", st.Reason, ReasonStaleDir)
	}
	if st.DeveloperDir != missing {
		t.Fatalf("DeveloperDir = %q, want the stale path kept for repair", st.DeveloperDir)
	}
	if st.Installed {
		t.Fatal("Installed = true for a directory that does not exist")
	}
}

func TestProbeDeveloperDirWithoutGit(t *testing.T) {
	dir := t.TempDir() // exists, but there is no usr/bin/git in it
	st := Probe(context.Background(), ProbeOpts{
		GOOS:           "darwin",
		RunXcodeSelect: answerXcodeSelect(dir, new([]string)),
		LookPath:       notOnPath,
	})
	if st.Reason != ReasonDirNoGit {
		t.Fatalf("Reason = %q, want %q", st.Reason, ReasonDirNoGit)
	}
}

func TestProbeInstalledReportsPathAndVersion(t *testing.T) {
	dir := devDir(t, true)
	bin := filepath.Join(dir, "usr", "bin", "git")
	st := Probe(context.Background(), ProbeOpts{
		GOOS:           "darwin",
		RunXcodeSelect: answerXcodeSelect(dir, new([]string)),
		RunVersion: func(_ context.Context, got string) (string, error) {
			if got != bin {
				t.Fatalf("RunVersion bin = %q, want %q", got, bin)
			}
			return "git version 2.39.5 (Apple Git-154)\n", nil
		},
	})
	if !st.Installed {
		t.Fatalf("Installed = false, reason %q", st.Reason)
	}
	if st.Detail != bin {
		t.Fatalf("Detail = %q, want %q", st.Detail, bin)
	}
	if st.Version != "2.39.5" {
		t.Fatalf("Version = %q, want 2.39.5", st.Version)
	}
}

// The reason this package stats instead of execs: on a machine with no tools,
// running git would open the macOS install dialog. A probe must never do that.
func TestProbeNeverSpawnsGitWhenToolsAreMissing(t *testing.T) {
	versionCalls := 0
	opts := ProbeOpts{
		GOOS:           "darwin",
		RunXcodeSelect: noXcodeSelect,
		LookPath:       notOnPath,
		RunVersion: func(context.Context, string) (string, error) {
			versionCalls++
			return "git version 2.39.5\n", nil
		},
	}
	Probe(context.Background(), opts)

	if versionCalls != 0 {
		t.Fatalf("RunVersion called %d times with no developer directory; that spawns the install dialog", versionCalls)
	}
}

func TestProbeStaleDirDoesNotSpawnGit(t *testing.T) {
	versionCalls := 0
	Probe(context.Background(), ProbeOpts{
		GOOS:           "darwin",
		RunXcodeSelect: answerXcodeSelect(filepath.Join(t.TempDir(), "gone"), new([]string)),
		LookPath:       notOnPath,
		RunVersion: func(context.Context, string) (string, error) {
			versionCalls++
			return "", nil
		},
	})
	if versionCalls != 0 {
		t.Fatalf("RunVersion called %d times for a stale directory", versionCalls)
	}
}

// A binary that exists but cannot answer --version is a broken toolchain, and
// the user's remedy is the same as for a missing one.
func TestProbeBrokenBinaryIsMissing(t *testing.T) {
	dir := devDir(t, true)
	st := Probe(context.Background(), ProbeOpts{
		GOOS:           "darwin",
		RunXcodeSelect: answerXcodeSelect(dir, new([]string)),
		RunVersion:     func(context.Context, string) (string, error) { return "", errors.New("killed: 9") },
	})
	if st.Installed {
		t.Fatal("Installed = true for a git that cannot report its version")
	}
	if st.Reason != ReasonDirNoGit {
		t.Fatalf("Reason = %q, want %q", st.Reason, ReasonDirNoGit)
	}
}

func TestProbeAsksOnlyXcodeSelectForTheDirectory(t *testing.T) {
	var calls []string
	dir := devDir(t, true)
	Probe(context.Background(), ProbeOpts{
		GOOS:           "darwin",
		RunXcodeSelect: answerXcodeSelect(dir, &calls),
		RunVersion:     func(context.Context, string) (string, error) { return "git version 2.39.5\n", nil },
	})
	if len(calls) != 1 || calls[0] != "-p" {
		t.Fatalf("xcode-select calls = %v, want exactly [-p]", calls)
	}
}

func TestProbeNonDarwin(t *testing.T) {
	st := Probe(context.Background(), ProbeOpts{
		GOOS: "linux",
		// A linux host must not consult xcode-select at all.
		RunXcodeSelect: func(context.Context, ...string) (string, error) {
			t.Fatal("xcode-select consulted on a non-darwin host")
			return "", nil
		},
	})
	if st.Reason != ReasonNotDarwin {
		t.Fatalf("Reason = %q, want %q", st.Reason, ReasonNotDarwin)
	}
	if st.Reason.ShortLabel() != "n/a" {
		t.Fatalf("ShortLabel = %q, want n/a", st.Reason.ShortLabel())
	}
}

// notOnPath is a LookPath with nothing installed, like a Mac with no package
// manager git either.
func notOnPath(string) (string, error) {
	return "", errors.New("not found")
}

// An engineer's Homebrew git counts even with no Command Line Tools. The
// fallback must not fire for the shim, though: probing the shim is the popup.
func TestProbeAcceptsPathGitWithoutDeveloperTools(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "git")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\necho 'git version 2.43.0'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	st := Probe(context.Background(), ProbeOpts{
		GOOS:           "darwin",
		RunXcodeSelect: noXcodeSelect,
		LookPath: func(string) (string, error) {
			return bin, nil
		},
		RunVersion: func(_ context.Context, got string) (string, error) {
			if got != bin {
				t.Fatalf("RunVersion bin = %q, want %q", got, bin)
			}
			return "git version 2.43.0\n", nil
		},
	})
	if !st.Installed {
		t.Fatalf("Installed = false for a real PATH git; reason %q", st.Reason)
	}
	if st.Detail != bin || st.Version != "2.43.0" {
		t.Fatalf("Detail = %q Version = %q", st.Detail, st.Version)
	}
}

func TestProbeRejectsShimOnPath(t *testing.T) {
	versionCalls := 0
	st := Probe(context.Background(), ProbeOpts{
		GOOS:           "darwin",
		RunXcodeSelect: noXcodeSelect,
		LookPath: func(string) (string, error) {
			return shimPath, nil
		},
		RunVersion: func(context.Context, string) (string, error) {
			versionCalls++
			return "git version 2.39.5\n", nil
		},
	})
	if st.Installed {
		t.Fatal("Installed = true from the Apple shim, which proves nothing")
	}
	if versionCalls != 0 {
		t.Fatalf("RunVersion called %d times for the shim; that opens the install dialog", versionCalls)
	}
	if st.Reason != ReasonNoDeveloperDir {
		t.Fatalf("Reason = %q, want %q", st.Reason, ReasonNoDeveloperDir)
	}
}
