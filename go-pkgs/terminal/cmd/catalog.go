package cmd

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/xhd2015/dot-pkgs/go-pkgs/terminal/cmd/models"
	cmdtypes "github.com/xhd2015/dot-pkgs/go-pkgs/terminal/cmd/types"
)

// cmdTabPattern is a canonical tab address (`cmd:1`), no directory suffix.
var cmdTabPattern = regexp.MustCompile(`^` + regexp.QuoteMeta(cmdtypes.TabPrefix) + `[0-9]{1,6}$`)

// cmdTabDirPattern is the directory form the `/terminal` page uses:
// `cmd:41@/path/to/checkout`. The serial is the transcript identity; the
// checkout suffix is dropped before filtering.
var cmdTabDirPattern = regexp.MustCompile(`^(` + regexp.QuoteMeta(cmdtypes.TabPrefix) + `[0-9]{1,6})@.+$`)

func tabAddress(serial int64) string {
	return cmdtypes.TabPrefix + strconv.FormatInt(serial, 10)
}

// normalizeTab normalizes the tab a request asks for; "" means the whole
// scope. The first tab also owns runs recorded before tabs existed.
func normalizeTab(raw string) string {
	tab := strings.TrimSpace(raw)
	if m := cmdTabDirPattern.FindStringSubmatch(tab); m != nil {
		tab = m[1]
	}
	if !cmdTabPattern.MatchString(tab) {
		return ""
	}
	serial, err := strconv.ParseInt(strings.TrimPrefix(tab, cmdtypes.TabPrefix), 10, 64)
	if err != nil || serial <= 0 {
		return ""
	}
	return tabAddress(serial)
}

// tabMatches decides whether a run shows in the caller's tab. The filter is
// applied at read time, so a run's id keeps working from anywhere.
func tabMatches(runTab, tab string) bool {
	switch {
	case tab == "":
		return true
	case tab == cmdtypes.TabFirst:
		return runTab == "" || runTab == cmdtypes.TabFirst
	default:
		return runTab == tab
	}
}

func suggestPage(items []models.CatalogItem, candidates int, q string, offset, limit int) models.SuggestPage {
	if limit <= 0 || limit > cmdtypes.SuggestMax {
		limit = cmdtypes.SuggestLimit
	}
	if offset < 0 {
		offset = 0
	}
	total := len(items)
	if offset > total {
		offset = total
	}
	end := offset + limit
	if end > total {
		end = total
	}
	page := items[offset:end]
	if page == nil {
		page = []models.CatalogItem{}
	}
	if candidates < total {
		candidates = total
	}
	return models.SuggestPage{Items: page, Offset: offset, Limit: limit, Total: total, Candidates: candidates, Q: q}
}

// workspaceCommands reads what the workspace declares, in place: package
// scripts (root and one level down) and Makefile targets.
func workspaceCommands(workspace string) []models.CatalogItem {
	items := []models.CatalogItem{}
	if workspace == "" {
		return items
	}
	seen := map[string]bool{}
	add := func(item models.CatalogItem) {
		if item.Command == "" || seen[item.Command] {
			return
		}
		seen[item.Command] = true
		items = append(items, item)
	}
	for _, pkg := range packageJSONPaths(workspace) {
		for _, script := range packageScripts(pkg.path) {
			command := "npm run " + script
			if pkg.dir != "" {
				command = "npm --prefix " + pkg.dir + " run " + script
			}
			add(models.CatalogItem{Command: command, Source: "package.json", Detail: pkg.dir})
		}
	}
	for _, target := range makefileTargets(filepath.Join(workspace, "Makefile")) {
		add(models.CatalogItem{Command: "make " + target, Source: "Makefile"})
	}
	return items
}

type packageJSONRef struct {
	path string
	dir  string
}

func packageJSONPaths(workspace string) []packageJSONRef {
	refs := []packageJSONRef{}
	root := filepath.Join(workspace, "package.json")
	if info, err := os.Stat(root); err == nil && !info.IsDir() {
		refs = append(refs, packageJSONRef{path: root})
	}
	entries, err := os.ReadDir(workspace)
	if err != nil {
		return refs
	}
	for _, entry := range entries {
		if !entry.IsDir() || len(refs) >= 5 {
			continue
		}
		name := entry.Name()
		if strings.HasPrefix(name, ".") || name == "node_modules" || name == "vendor" {
			continue
		}
		path := filepath.Join(workspace, name, "package.json")
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			refs = append(refs, packageJSONRef{path: path, dir: name})
		}
	}
	return refs
}

func packageScripts(path string) []string {
	var pkg struct {
		Scripts map[string]string `json:"scripts"`
	}
	if err := readJSONFile(path, &pkg); err != nil {
		return nil
	}
	names := make([]string, 0, len(pkg.Scripts))
	for name := range pkg.Scripts {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func makefileTargets(path string) []string {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	targets := []string{}
	seen := map[string]bool{}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "\t") || strings.HasPrefix(line, "#") {
			continue
		}
		name, _, found := strings.Cut(line, ":")
		name = strings.TrimSpace(name)
		if !found || name == "" || strings.HasPrefix(name, ".") || strings.ContainsAny(name, " =$%") || seen[name] {
			continue
		}
		seen[name] = true
		targets = append(targets, name)
	}
	return targets
}
