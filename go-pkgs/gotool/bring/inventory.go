package bring

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"

	"github.com/xhd2015/dot-pkgs/go-pkgs/gotool/mod/scan"
	"golang.org/x/mod/modfile"
)

// Inventory is the in-process model of registered projects, their modules, and
// soft-skipped registry paths.
type Inventory struct {
	Projects     []InventoryProject
	SkippedPaths []string
}

// InventoryProject is one existing registered main-repo path and its Go modules.
type InventoryProject struct {
	Path    string
	Modules []InventoryModule
}

// InventoryModule describes one go.mod under a project.
type InventoryModule struct {
	Dir      string // relative to project Path; "." for root
	Path     string // module path from go.mod
	Requires []InventoryRequire
	Replaces []InventoryReplace
}

// InventoryRequire is a single require directive from go.mod.
type InventoryRequire struct {
	Path    string
	Version string
}

// InventoryReplace is a single replace directive from go.mod.
type InventoryReplace struct {
	OldPath    string
	NewPath    string
	NewVersion string
}

// Edge is a require from a consumer module to a dependency module path whose
// owner project is known in the inventory.
type Edge struct {
	ConsumerProject string
	ConsumerModule  string
	DepPath         string
	DepVersion      string
	OwnerProject    string
}

// BuildInventory scans every registered project's modules, soft-skips registry
// paths that no longer exist, and lets callers resolve module ownership.
func BuildInventory(projects []Project) (Inventory, error) {
	var inv Inventory
	for _, project := range projects {
		projectPath := project.Path
		if _, err := os.Stat(projectPath); err != nil {
			if os.IsNotExist(err) {
				inv.SkippedPaths = append(inv.SkippedPaths, projectPath)
				continue
			}
			return inv, err
		}
		if st, err := os.Stat(projectPath); err != nil || !st.IsDir() {
			// A registry entry naming a file is not a project scan target.
			continue
		}

		modules, err := scan.Scan(projectPath, scan.Options{})
		if err != nil {
			return inv, err
		}

		entry := InventoryProject{Path: projectPath}
		for _, m := range modules {
			mod := InventoryModule{
				Dir:  m.Dir,
				Path: m.Path,
			}
			for _, req := range m.Requires {
				mod.Requires = append(mod.Requires, InventoryRequire{
					Path:    req.Path,
					Version: req.Version,
				})
			}
			for _, repl := range m.Replaces {
				mod.Replaces = append(mod.Replaces, InventoryReplace{
					OldPath:    repl.OldPath,
					NewPath:    repl.NewPath,
					NewVersion: repl.NewVersion,
				})
			}
			// scan.Scan uses modfile.Parse, which rejects the entire require
			// block when any require has an invalid major/path version pair
			// (e.g. example.com/external v9.9.9). Fall back to a tolerant
			// require parser so valid sibling requires still surface as edges.
			if len(mod.Requires) == 0 {
				modDir := projectPath
				if m.Dir != "" && m.Dir != "." {
					modDir = filepath.Join(projectPath, filepath.FromSlash(m.Dir))
				}
				if reqs, err := ParseRequiresTolerant(filepath.Join(modDir, "go.mod")); err == nil && len(reqs) > 0 {
					mod.Requires = reqs
				}
			}
			entry.Modules = append(entry.Modules, mod)
		}
		inv.Projects = append(inv.Projects, entry)
	}
	return inv, nil
}

// ParseRequiresTolerant extracts require path@version pairs from go.mod even
// when strict modfile validation would reject some versions.
func ParseRequiresTolerant(goModPath string) ([]InventoryRequire, error) {
	data, err := os.ReadFile(goModPath)
	if err != nil {
		return nil, err
	}
	if f, err := modfile.Parse(goModPath, data, nil); err == nil {
		var out []InventoryRequire
		for _, req := range f.Require {
			out = append(out, InventoryRequire{Path: req.Mod.Path, Version: req.Mod.Version})
		}
		return out, nil
	}
	// Line-oriented fallback: handle `require path ver` and parenthesized blocks.
	var out []InventoryRequire
	inBlock := false
	sc := bufio.NewScanner(strings.NewReader(string(data)))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if i := strings.Index(line, "//"); i >= 0 {
			line = strings.TrimSpace(line[:i])
		}
		if line == "" {
			continue
		}
		if !inBlock {
			if line == "require (" {
				inBlock = true
				continue
			}
			if strings.HasPrefix(line, "require ") && !strings.HasPrefix(line, "require (") {
				rest := strings.TrimSpace(strings.TrimPrefix(line, "require "))
				if path, ver, ok := splitRequirePathVersion(rest); ok {
					out = append(out, InventoryRequire{Path: path, Version: ver})
				}
			}
			continue
		}
		if line == ")" {
			inBlock = false
			continue
		}
		if path, ver, ok := splitRequirePathVersion(line); ok {
			out = append(out, InventoryRequire{Path: path, Version: ver})
		}
	}
	return out, sc.Err()
}

func splitRequirePathVersion(s string) (path, version string, ok bool) {
	fields := strings.Fields(s)
	if len(fields) < 2 {
		return "", "", false
	}
	path = fields[0]
	version = fields[1]
	if path == "" || version == "" {
		return "", "", false
	}
	if version[0] != 'v' && !strings.Contains(version, "-") {
		return "", "", false
	}
	return path, version, true
}

// FindOwner returns the registered project path that owns modulePath.
func (inv Inventory) FindOwner(modulePath string) (projectPath string, ok bool) {
	if modulePath == "" {
		return "", false
	}
	for _, p := range inv.Projects {
		for _, m := range p.Modules {
			if m.Path == modulePath {
				return p.Path, true
			}
		}
	}
	return "", false
}

// CrossEdges returns require edges where consumer and owner projects both
// known and differ.
func (inv Inventory) CrossEdges() []Edge {
	return inv.collectEdges(true)
}

// IntraEdges returns require edges where consumer and owner projects both
// known and equal.
func (inv Inventory) IntraEdges() []Edge {
	return inv.collectEdges(false)
}

func (inv Inventory) collectEdges(cross bool) []Edge {
	var edges []Edge
	for _, p := range inv.Projects {
		for _, m := range p.Modules {
			for _, req := range m.Requires {
				if req.Path == "" {
					continue
				}
				owner, ok := inv.FindOwner(req.Path)
				if !ok {
					continue
				}
				sameProject := owner == p.Path
				if cross == sameProject {
					continue
				}
				edges = append(edges, Edge{
					ConsumerProject: p.Path,
					ConsumerModule:  m.Path,
					DepPath:         req.Path,
					DepVersion:      req.Version,
					OwnerProject:    owner,
				})
			}
		}
	}
	return edges
}
