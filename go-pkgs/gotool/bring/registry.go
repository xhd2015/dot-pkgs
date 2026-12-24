// Package bring materializes dependency projects as linked worktrees under a
// consumer checkout's external/ directory and ranks registered projects by
// whether the consumer's go.mod requires them.
//
// It is the shared core behind `wrk --bring` and eluc's Bring control.
package bring

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/xhd2015/dot-pkgs/go-pkgs/pathfmt"
)

// Project is one registered main repository.
type Project struct {
	// Name is the project's display name (normally the basename of Path).
	Name string
	Path string
}

// projectsFile mirrors the wrk projects.json schema. Only the path is used
// here; writing the registry stays with the owner.
type projectsFile struct {
	Projects []struct {
		Path string `json:"path"`
	} `json:"projects"`
}

// DefaultWrkHome returns WRK_HOME when set, otherwise ~/.wrk.
func DefaultWrkHome() (string, error) {
	if home := filepath.Clean(os.Getenv("WRK_HOME")); os.Getenv("WRK_HOME") != "" {
		abs, err := filepath.Abs(home)
		if err != nil {
			return "", fmt.Errorf("resolve WRK_HOME: %w", err)
		}
		return abs, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home dir: %w", err)
	}
	return filepath.Join(home, ".wrk"), nil
}

// LoadRegistered reads registered main repositories from {wrkHome}/projects.json.
// An empty wrkHome uses DefaultWrkHome. A missing file returns an empty list.
// Paths are normalized to absolute paths; names are their basenames; the result
// is sorted by path, matching the wrk registry's read order.
func LoadRegistered(wrkHome string) ([]Project, error) {
	home := wrkHome
	if home == "" {
		var err error
		home, err = DefaultWrkHome()
		if err != nil {
			return nil, err
		}
	}
	data, err := os.ReadFile(filepath.Join(home, "projects.json"))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("read projects.json: %w", err)
	}
	var pf projectsFile
	if err := json.Unmarshal(data, &pf); err != nil {
		return nil, fmt.Errorf("parse projects.json: %w", err)
	}
	seen := make(map[string]struct{}, len(pf.Projects))
	out := make([]Project, 0, len(pf.Projects))
	for _, p := range pf.Projects {
		abs, err := normalizeDir(p.Path)
		if err != nil || abs == "" {
			continue
		}
		if _, ok := seen[abs]; ok {
			continue
		}
		seen[abs] = struct{}{}
		out = append(out, Project{Name: filepath.Base(abs), Path: abs})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, nil
}

func normalizeDir(path string) (string, error) {
	if path == "" {
		return "", nil
	}
	expanded := pathfmt.ExpandHome(path)
	abs, err := filepath.Abs(expanded)
	if err != nil {
		return "", err
	}
	return filepath.Clean(abs), nil
}

// samePath compares two directories after resolving symlinks when possible.
func samePath(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	aa, errA := normalizeDir(a)
	bb, errB := normalizeDir(b)
	if errA != nil || errB != nil {
		return false
	}
	if aa == bb {
		return true
	}
	ra, errA := filepath.EvalSymlinks(aa)
	rb, errB := filepath.EvalSymlinks(bb)
	return errA == nil && errB == nil && filepath.Clean(ra) == filepath.Clean(rb)
}
