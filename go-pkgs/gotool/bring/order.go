package bring

import (
	"fmt"
	"os"
	"sort"

	"github.com/xhd2015/dot-pkgs/go-pkgs/gotool/mod/scan"
)

// Candidate is one registered project offered by the Bring control.
type Candidate struct {
	Project
	// Dep is true when the target project's go.mod requires a module owned by
	// this project (direct or indirect). Dep candidates sort first.
	Dep bool
	// Module is the required module path that matched this project, if any.
	Module string
}

// Candidates lists registered projects ordered for a target project:
//
//  1. projects whose module path appears in the target's go.mod require list
//     (direct and indirect), sorted by name;
//  2. every other registered project, sorted by name.
//
// The target itself is excluded. Registered paths that no longer exist are
// skipped rather than failing the whole list.
func Candidates(targetPath string, registered []Project) ([]Candidate, error) {
	target, err := normalizeDir(targetPath)
	if err != nil {
		return nil, fmt.Errorf("resolve target project: %w", err)
	}
	if _, err := os.Stat(target); err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("target project does not exist: %s", target)
		}
		return nil, err
	}
	wanted := make(map[string]struct{})
	targetModules, err := scan.Scan(target, scan.Options{})
	if err != nil {
		return nil, fmt.Errorf("scan target modules: %w", err)
	}
	for _, m := range targetModules {
		for _, req := range m.Requires {
			if req.Path != "" {
				wanted[req.Path] = struct{}{}
			}
		}
	}

	names := make(map[string]string, len(registered))
	projects := make([]Project, 0, len(registered))
	seen := make(map[string]struct{}, len(registered))
	for _, p := range registered {
		path, err := normalizeDir(p.Path)
		if err != nil || path == "" {
			continue
		}
		if samePath(path, target) {
			continue
		}
		if _, ok := seen[path]; ok {
			continue
		}
		seen[path] = struct{}{}
		name := p.Name
		if name == "" {
			name = baseName(path)
		}
		names[path] = name
		projects = append(projects, Project{Name: name, Path: path})
	}
	inv, err := BuildInventory(projects)
	if err != nil {
		return nil, fmt.Errorf("scan registered modules: %w", err)
	}

	out := make([]Candidate, 0, len(inv.Projects))
	for _, p := range inv.Projects {
		name := names[p.Path]
		if name == "" {
			name = baseName(p.Path)
		}
		cand := Candidate{Project: Project{Name: name, Path: p.Path}}
		for _, m := range p.Modules {
			if m.Path == "" {
				continue
			}
			if _, ok := wanted[m.Path]; ok {
				cand.Dep = true
				cand.Module = m.Path
				break
			}
		}
		out = append(out, cand)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Dep != out[j].Dep {
			return out[i].Dep
		}
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].Path < out[j].Path
	})
	return out, nil
}

func baseName(path string) string {
	for i := len(path) - 1; i >= 0; i-- {
		if path[i] == '/' || path[i] == '\\' {
			return path[i+1:]
		}
	}
	return path
}
