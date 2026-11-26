// Package rebasehook discovers a repository-configured resolver for rebase
// conflicts and runs `git rebase` around it.
//
// A repository opts in by committing a resolver at
//
//	script/git/hooks/rebase/on-conflict.sh          (shell)
//	script/git/hooks/rebase/on-conflict/run.sh      (shell)
//	script/git/hooks/rebase/on-conflict/*.go        (Go, package main)
//
// Discovery is by file presence only: there is nothing to register and no
// config key to remember. When several forms exist the first of the three
// wins, so a repository can keep a shell script in front of a Go tool.
//
// Both forms run with the working directory set to the resolver's own
// directory, and a resolver that must find the repository root asks Git:
// `git rev-parse --show-toplevel`.
package rebasehook

import (
	"context"
	"fmt"
	"go/parser"
	"go/token"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Kind is how a discovered resolver is executed.
type Kind string

const (
	// KindShell runs the resolver with bash.
	KindShell Kind = "shell"
	// KindGo builds the resolver package and runs the resulting binary.
	KindGo Kind = "go"
)

// HookPath is the resolver location, relative to the repository toplevel.
const HookPath = "script/git/hooks/rebase/on-conflict"

// OnConflict is a repository-configured resolver for rebase conflicts.
type OnConflict struct {
	Kind Kind
	// Script is the file bash runs (KindShell only).
	Script string
	// PkgDir is the Go package directory (KindGo only).
	PkgDir string
	// Dir is the working directory the resolver runs in: the directory that
	// holds it, so it can address its own assets by relative path.
	Dir string
	// Toplevel is the repository root the resolver was found in (the main
	// checkout when FromMain is set).
	Toplevel string
	// Worktree is the checkout the rebase runs in. It equals Toplevel unless
	// the resolver came from another worktree of the same repository.
	Worktree string
	// FromMain is true when the resolver was found in the main checkout
	// because this worktree does not carry it (a branch that predates the
	// hook). The configuration belongs to the repository, not to one commit.
	FromMain bool
}

// String renders the resolver for an operator log line.
func (h *OnConflict) String() string {
	if h == nil {
		return ""
	}
	switch h.Kind {
	case KindShell:
		return "on-conflict shell hook " + h.Script
	case KindGo:
		return "on-conflict Go hook " + h.PkgDir
	}
	return "on-conflict hook"
}

// Resolve finds the resolver configured for the repository that contains dir.
// It returns (nil, nil) when the repository configures none, which is the
// common case and not an error.
func Resolve(dir string) (*OnConflict, error) {
	toplevel, err := ShowToplevel(dir)
	if err != nil {
		return nil, err
	}
	if hook := find(toplevel, false); hook != nil {
		hook.Worktree = toplevel
		return hook, nil
	}
	mainPath, err := MainWorktreePath(toplevel)
	if err != nil || mainPath == "" || samePath(mainPath, toplevel) {
		return nil, nil
	}
	// A worktree created before the hook was committed still belongs to a
	// repository that configures one: look in the main checkout.
	hook := find(mainPath, true)
	if hook != nil {
		hook.Worktree = toplevel
	}
	return hook, nil
}

// find looks for a resolver under one repository root.
func find(toplevel string, fromMain bool) *OnConflict {
	root := filepath.Join(toplevel, filepath.FromSlash(HookPath))
	if info, err := os.Stat(root + ".sh"); err == nil && !info.IsDir() {
		return &OnConflict{
			Kind:     KindShell,
			Script:   root + ".sh",
			Dir:      filepath.Dir(root + ".sh"),
			Toplevel: toplevel,
			FromMain: fromMain,
		}
	}
	if info, err := os.Stat(filepath.Join(root, "run.sh")); err == nil && !info.IsDir() {
		return &OnConflict{
			Kind:     KindShell,
			Script:   filepath.Join(root, "run.sh"),
			Dir:      root,
			Toplevel: toplevel,
			FromMain: fromMain,
		}
	}
	if hasMainPackage(root) {
		return &OnConflict{
			Kind:     KindGo,
			PkgDir:   root,
			Dir:      root,
			Toplevel: toplevel,
			FromMain: fromMain,
		}
	}
	return nil
}

// hasMainPackage reports whether dir holds at least one non-test Go file that
// declares package main. `go build ./script/git/hooks/rebase/on-conflict` only
// produces a program for such a package, so anything else means "no resolver"
// rather than "a resolver that fails to build".
func hasMainPackage(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	fset := token.NewFileSet()
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, filepath.Join(dir, name), nil, parser.PackageClauseOnly)
		if err != nil || file.Name == nil {
			continue
		}
		if file.Name.Name == "main" {
			return true
		}
	}
	return false
}

// Run executes the resolver with stdout/stderr forwarded. A shell resolver is
// run by bash (so it needs no executable bit); a Go resolver is built first,
// then run. Both run with Dir as their working directory.
func (h *OnConflict) Run(ctx context.Context, stdout, stderr io.Writer) error {
	if h == nil {
		return nil
	}
	command := ""
	cleanup := func() {}
	if h.Kind == KindGo {
		dir, err := os.MkdirTemp("", "dot-pkgs-rebase-on-conflict-*")
		if err != nil {
			return fmt.Errorf("build %s: %w", h.String(), err)
		}
		cleanup = func() { _ = os.RemoveAll(dir) }
		command = filepath.Join(dir, "on-conflict")
		build := exec.CommandContext(ctx, "go", "build", "-o", command, "./"+filepath.ToSlash(HookPath))
		build.Dir = h.Toplevel
		build.Env = h.env(os.Environ())
		build.Stdout = writerOrDiscard(stdout)
		build.Stderr = writerOrDiscard(stderr)
		if err := build.Run(); err != nil {
			cleanup()
			return fmt.Errorf("build %s: %w", h.String(), err)
		}
	} else {
		command = h.Script
	}
	defer cleanup()

	var cmd *exec.Cmd
	if h.Kind == KindGo {
		cmd = exec.CommandContext(ctx, command)
	} else {
		cmd = exec.CommandContext(ctx, "bash", command)
	}
	cmd.Dir = h.Dir
	cmd.Env = h.env(os.Environ())
	cmd.Stdout = writerOrDiscard(stdout)
	cmd.Stderr = writerOrDiscard(stderr)
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s: %w", h.String(), err)
	}
	return nil
}

// env is the environment a resolver runs with. A resolver taken from another
// worktree still has to operate on the checkout being rebased, so the target is
// pinned with GIT_DIR/GIT_WORK_TREE: inside the resolver
// `git rev-parse --show-toplevel` then answers with that checkout, not with the
// one that holds the resolver. A resolver found in the checkout being rebased
// needs no pinning — its own directory is already inside it.
func (h *OnConflict) env(base []string) []string {
	if !h.FromMain || h.Worktree == "" || samePath(h.Worktree, h.Toplevel) {
		return base
	}
	gitDir, err := GitDirFrom(h.Toplevel, h.Worktree)
	if err != nil {
		return base
	}
	return append(base, "GIT_DIR="+gitDir, "GIT_WORK_TREE="+h.Worktree)
}

func writerOrDiscard(w io.Writer) io.Writer {
	if w == nil {
		return io.Discard
	}
	return w
}

// ShowToplevel returns the absolute root of the working tree that contains dir.
func ShowToplevel(dir string) (string, error) {
	out, err := gitText(dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", fmt.Errorf("git rev-parse --show-toplevel in %s: %w", dir, err)
	}
	toplevel := strings.TrimSpace(out)
	if toplevel == "" {
		return "", fmt.Errorf("empty git toplevel for %s", dir)
	}
	return toplevel, nil
}

// GitDirFrom returns the absolute git directory of the checkout at worktree,
// whose repository root is toplevel. Git resolves a linked worktree's own git
// directory from that checkout, so the probe runs there.
func GitDirFrom(toplevel, worktree string) (string, error) {
	dir := toplevel
	if worktree != "" {
		dir = worktree
	}
	out, err := gitText(dir, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

// MainWorktreePath returns the main checkout that owns the repository
// containing dir (dir itself when dir is that checkout).
func MainWorktreePath(dir string) (string, error) {
	out, err := gitText(dir, "worktree", "list", "--porcelain")
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(out, "\n") {
		if path, ok := strings.CutPrefix(line, "worktree "); ok {
			path = strings.TrimSpace(path)
			if path != "" {
				return path, nil
			}
		}
	}
	return "", fmt.Errorf("no worktree entries for %s", dir)
}

// gitText runs one read-only git command and returns its stdout.
func gitText(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("%s", msg)
	}
	return string(out), nil
}

func samePath(a, b string) bool {
	if a == b {
		return true
	}
	ra, errA := filepath.EvalSymlinks(a)
	rb, errB := filepath.EvalSymlinks(b)
	if errA == nil && errB == nil {
		return ra == rb
	}
	return filepath.Clean(a) == filepath.Clean(b)
}
