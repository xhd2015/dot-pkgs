package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/xhd2015/dot-pkgs/go-pkgs/pathfmt"
	"github.com/xhd2015/dot-pkgs/go-pkgs/terminal/cmd/models"
	cmdtypes "github.com/xhd2015/dot-pkgs/go-pkgs/terminal/cmd/types"
)

func cwdPath(dir string) string {
	return filepath.Join(dir, "cwd.json")
}

// normalizeDir resolves a directory without asking whether it exists:
// environment variables and a leading tilde are expanded, and a relative path
// resolves against base (or the process's own directory when base is empty).
func normalizeDir(raw, base string) (string, error) {
	path := strings.TrimSpace(raw)
	if path == "" {
		return "", errors.New("directory is required")
	}
	path = os.ExpandEnv(path)
	path = pathfmt.Expand(path)
	if path == "" {
		return "", errors.New("directory is required")
	}
	if !filepath.IsAbs(path) {
		if base != "" {
			path = filepath.Join(base, path)
		} else {
			abs, err := filepath.Abs(path)
			if err != nil {
				return "", errors.New("invalid directory")
			}
			path = abs
		}
	}
	abs := filepath.Clean(path)
	if !filepath.IsAbs(abs) {
		return "", errors.New("directory must be absolute")
	}
	return abs, nil
}

func dirExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// expandDir resolves a directory the Cmd API writes to: the result must be an
// existing directory. The refusal names the path — "directory is unavailable"
// alone left the reader guessing which directory the request meant.
func expandDir(raw, base string) (string, error) {
	abs, err := normalizeDir(raw, base)
	if err != nil {
		return "", err
	}
	if !dirExists(abs) {
		return "", fmt.Errorf("directory is unavailable: %s", abs)
	}
	return abs, nil
}

// ResolveDir expands and validates a directory the way the Cmd API does:
// environment variables and leading tilde are expanded, relative paths resolve
// against the process's current directory, and the result must be an existing
// directory.
func ResolveDir(raw string) (string, error) {
	return expandDir(raw, "")
}

func expandTilde(pattern string) string {
	if pattern != "~" && !strings.HasPrefix(pattern, "~/") {
		return pattern
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return pattern
	}
	return filepath.Join(home, strings.TrimPrefix(pattern, "~"))
}

func readCwdState(dir string) models.CwdState {
	var state models.CwdState
	_ = readJSONFile(cwdPath(dir), &state)
	state.Cwd = pathfmt.ExpandHome(state.Cwd)
	for i, recent := range state.Recent {
		state.Recent[i] = pathfmt.ExpandHome(recent)
	}
	return state
}

func writeCwdState(dir string, state models.CwdState) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	stored := state
	stored.Cwd = pathfmt.FoldHome(state.Cwd)
	if len(state.Recent) > 0 {
		stored.Recent = make([]string, len(state.Recent))
		for i, recent := range state.Recent {
			stored.Recent[i] = pathfmt.FoldHome(recent)
		}
	}
	return writeJSONFile(cwdPath(dir), stored)
}

func rememberCwd(recent []string, cwd string) []string {
	out := make([]string, 0, len(recent)+1)
	out = append(out, cwd)
	for _, item := range recent {
		if item == "" || item == cwd {
			continue
		}
		out = append(out, item)
		if len(out) >= cmdtypes.CwdKeep {
			break
		}
	}
	return out
}

// scopeCwd is the directory a Cmd request addresses: the tab's pinned path when
// the request carries one, else the scope's own selection. It never substitutes
// a working directory for a pinned path that has gone — the reader is shown the
// path the request uses (CwdView.Available says whether it still exists), so it
// must be the path itself that is reported.
func (e *Engine) scopeCwd(ctx context.Context, scope models.Scope, raw string) string {
	if path := strings.TrimSpace(raw); path != "" {
		if cwd, err := normalizeDir(path, ""); err == nil {
			return cwd
		}
	}
	cwd, err := e.scopeSelection(ctx, scope)
	if err != nil {
		return ""
	}
	return cwd
}

// scopeSelection is the directory this scope chose: a dir-keyed tab's own
// selection (else the directory it was opened in), or a session's remembered
// directory (else its workspace). It reports what was chosen even when that
// path has since gone, and it never rewrites the choice.
func (e *Engine) scopeSelection(ctx context.Context, scope models.Scope) (string, error) {
	dir, err := e.scopeDir(scope)
	if err != nil {
		return "", err
	}
	if state := readCwdState(dir); state.Cwd != "" {
		return state.Cwd, nil
	}
	if scope.FixedDir != "" {
		return scope.FixedDir, nil
	}
	return e.workspaceFor(ctx, scope)
}

// cwdViewOf is the chip's answer: the directory itself (what every request will
// use), whether it is still there, and the remembered directories that are.
func cwdViewOf(cwd string, recent []string) models.CwdView {
	items := make([]models.CwdItem, 0, len(recent))
	seen := map[string]bool{}
	for _, path := range recent {
		if path == "" || seen[path] || !dirExists(path) {
			continue
		}
		seen[path] = true
		items = append(items, models.CwdItem{Path: path, Display: pathfmt.TildeHome(path)})
	}
	return models.CwdView{
		Cwd:       cwd,
		Display:   pathfmt.TildeHome(cwd),
		Available: dirExists(cwd),
		Recent:    items,
	}
}

func (e *Engine) setCwd(ctx context.Context, scope models.Scope, raw string) (models.CwdView, error) {
	base, _ := e.scopeSelection(ctx, scope)
	cwd, err := expandDir(raw, base)
	if err != nil {
		return models.CwdView{}, err
	}
	dir, err := e.scopeDir(scope)
	if err != nil {
		return models.CwdView{}, err
	}
	state := readCwdState(dir)
	state.Cwd = cwd
	state.Recent = rememberCwd(state.Recent, cwd)
	if err := writeCwdState(dir, state); err != nil {
		return models.CwdView{}, err
	}
	return e.cwdViewFor(ctx, scope, cwd, state), nil
}

// scopeBaseDir is the directory the scope belongs to: a dir-keyed tab's
// directory, or a session's workspace. It is offered beside the remembered
// directories so a reader can always get back to where the tab started, even
// though a read never writes that choice down.
func (e *Engine) scopeBaseDir(ctx context.Context, scope models.Scope) string {
	if scope.FixedDir != "" {
		return scope.FixedDir
	}
	return e.workspaceOrEmpty(ctx, scope)
}

// cwdViewFor builds the chip's answer with the current directory, the scope's
// base directory and the remembered directories that still exist.
func (e *Engine) cwdViewFor(ctx context.Context, scope models.Scope, cwd string, state models.CwdState) models.CwdView {
	recent := rememberCwd(state.Recent, cwd)
	if base := e.scopeBaseDir(ctx, scope); base != "" {
		recent = rememberCwd(recent, base)
	}
	return cwdViewOf(cwd, recent)
}
