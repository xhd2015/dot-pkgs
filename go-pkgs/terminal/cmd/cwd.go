package cmd

import (
	"context"
	"errors"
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

func expandDir(raw, base string) (string, error) {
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
	info, err := os.Stat(abs)
	if err != nil || !info.IsDir() {
		return "", errors.New("directory is unavailable")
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
	return state
}

func writeCwdState(dir string, state models.CwdState) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return writeJSONFile(cwdPath(dir), state)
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

// scopeCwd is the directory a Cmd read applies to: the tab's frozen cwd when
// the request carries one, else the scope's effective selection.
func (e *Engine) scopeCwd(ctx context.Context, scope models.Scope, raw string) string {
	if path := strings.TrimSpace(raw); path != "" {
		if cwd, err := expandDir(path, ""); err == nil {
			return cwd
		}
	}
	return e.effectiveCwdOrEmpty(ctx, scope)
}

func cwdViewOf(cwd string, recent []string) models.CwdView {
	items := make([]models.CwdItem, 0, len(recent))
	seen := map[string]bool{}
	for _, path := range recent {
		if path == "" || seen[path] {
			continue
		}
		seen[path] = true
		items = append(items, models.CwdItem{Path: path, Display: pathfmt.TildeHome(path)})
	}
	return models.CwdView{Cwd: cwd, Display: pathfmt.TildeHome(cwd), Recent: items}
}

func (e *Engine) effectiveCwd(ctx context.Context, scope models.Scope) (string, error) {
	dir, err := e.scopeDir(scope)
	if err != nil {
		return "", err
	}
	state := readCwdState(dir)
	// A dir-keyed tab keeps its own selection, keyed by the directory it was
	// opened in. The directory is the fallback, not the ceiling.
	if scope.FixedDir != "" {
		if state.Cwd != "" {
			if info, err := os.Stat(state.Cwd); err == nil && info.IsDir() {
				return state.Cwd, nil
			}
		}
		return scope.FixedDir, nil
	}
	if state.Cwd != "" {
		if info, err := os.Stat(state.Cwd); err == nil && info.IsDir() {
			return state.Cwd, nil
		}
	}
	workspace, err := e.workspaceFor(ctx, scope)
	if err != nil {
		return "", err
	}
	state.Cwd = workspace
	state.Recent = rememberCwd(state.Recent, workspace)
	_ = writeCwdState(dir, state)
	return workspace, nil
}

func (e *Engine) effectiveCwdOrEmpty(ctx context.Context, scope models.Scope) string {
	cwd, err := e.effectiveCwd(ctx, scope)
	if err != nil {
		if scope.FixedDir != "" {
			return scope.FixedDir
		}
		return e.workspaceOrEmpty(ctx, scope)
	}
	return cwd
}

func (e *Engine) setCwd(ctx context.Context, scope models.Scope, raw string) (models.CwdView, error) {
	base, _ := e.effectiveCwd(ctx, scope)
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
	return cwdViewOf(cwd, state.Recent), nil
}
