package git

import (
	"errors"
	"testing"
)

// These messages were captured from the real toolchain on macOS; they are what a
// missing CLI actually prints, not invented strings.
func TestLooksLikeMissingToolchainMatchesRealMessages(t *testing.T) {
	cases := []string{
		"xcrun: error: missing DEVELOPER_DIR path: /nonexistent",
		"xcrun: error: invalid active developer path (/Applications/Xcode.app/Contents/Developer), missing xcrun at: /Applications/Xcode.app/Contents/Developer/usr/bin/xcrun",
		"xcode-select: error: no developer tools were found, and no install could be requested",
		"xcode-select: error: unable to get active developer directory",
		`xcrun: error: Command Line Tools are not installed. Use xcode-select --install`,
		"git: error: missing DEVELOPER_DIR",
	}
	for _, msg := range cases {
		if !LooksLikeMissingToolchain(msg) {
			t.Errorf("not classified as a toolchain problem: %q", msg)
		}
		if !IsMissingToolchain(errors.New(msg)) {
			t.Errorf("IsMissingToolchain said no for %q", msg)
		}
	}
}

// The whole point is not sending someone to rotate a token over a missing
// toolchain, so unrelated git failures must stay unrelated.
func TestLooksLikeMissingToolchainIgnoresOtherGitFailures(t *testing.T) {
	cases := []string{
		"exit status 128",
		"fatal: Authentication failed for 'https://git.example/x.git/'",
		"fatal: not a git repository (or any of the parent directories): .git",
		"fatal: couldn't find remote ref master",
		"dial tcp 10.0.0.1:443: i/o timeout",
		"",
	}
	for _, msg := range cases {
		if LooksLikeMissingToolchain(msg) {
			t.Errorf("wrongly blamed the toolchain for %q", msg)
		}
	}
}

func TestIsMissingToolchainNil(t *testing.T) {
	if IsMissingToolchain(nil) {
		t.Fatal("nil error is not a toolchain problem")
	}
}
