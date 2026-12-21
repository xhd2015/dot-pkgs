package cmd

import (
	"errors"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/xhd2015/dot-pkgs/go-pkgs/git/worktree"
)

// `cd --main`: from a linked worktree, go back to the checkout everything is
// derived from.
//
// The question is answered from Git, never from the path's shape: a directory
// that is not in a checkout has no main to return to, and a checkout that is
// already the main one has nowhere to go. Both are decided by the repository
// layout (`.git` is a directory versus a file), which is also the test the Code
// tab's own "main" badge uses, so the two surfaces cannot disagree.
var errCmdMainNotGit = errors.New("cd --main: not inside a Git checkout")

// cmdMainCheckoutFor resolves the main checkout of the checkout that contains
// dir. dir may be anywhere inside that checkout — a subdirectory answers with
// the whole checkout's main, not with the subdirectory.
//
// Already on the main checkout returns dir unchanged: the command is a no-op
// there, not an error, because "get me to main" is satisfied.
func cmdMainCheckoutFor(dir string) (string, error) {
	if strings.TrimSpace(dir) == "" {
		return "", errCmdMainNotGit
	}
	toplevel, err := worktree.ShowToplevel(dir)
	if err != nil || strings.TrimSpace(toplevel) == "" {
		return "", errCmdMainNotGit
	}
	main, err := gitMainCheckout(toplevel)
	if err != nil || strings.TrimSpace(main) == "" {
		return "", errCmdMainNotGit
	}
	if samePath(main, toplevel) {
		// Already the main checkout: leave the caller where it is, including a
		// subdirectory, so the command cannot be used to jump to the root.
		return dir, nil
	}
	return main, nil
}

// gitMainCheckout returns the main worktree path for a git checkout. Linked
// worktrees share a common .git; the main checkout is its parent.
func gitMainCheckout(toplevel string) (string, error) {
	out, err := exec.Command("git", "-C", toplevel, "rev-parse", "--git-common-dir").Output()
	if err != nil {
		return "", err
	}
	common := strings.TrimSpace(string(out))
	if common == "" {
		return "", errCmdMainNotGit
	}
	if !filepath.IsAbs(common) {
		common = filepath.Join(toplevel, common)
	}
	common = canonicalizePath(common)
	if filepath.Base(common) == ".git" {
		return canonicalizePath(filepath.Dir(common)), nil
	}
	return canonicalizePath(toplevel), nil
}

func canonicalizePath(path string) string {
	path = filepath.Clean(path)
	if canon, err := filepath.EvalSymlinks(path); err == nil {
		return canon
	}
	return path
}

func samePath(a, b string) bool {
	if a == b {
		return true
	}
	return canonicalizePath(a) == canonicalizePath(b)
}
