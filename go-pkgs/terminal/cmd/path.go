package cmd

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/xhd2015/dot-pkgs/go-pkgs/terminal/cmd/models"
	cmdtypes "github.com/xhd2015/dot-pkgs/go-pkgs/terminal/cmd/types"
)

func cmdIsCdQuery(q string) bool {
	t := strings.TrimSpace(q)
	return t == "cd" || strings.HasPrefix(t, "cd ") || strings.HasPrefix(t, "cd\t")
}

func cmdIsCdCommand(command string) bool {
	t := strings.TrimSpace(strings.ToLower(command))
	return t == "cd" || strings.HasPrefix(t, "cd ") || strings.HasPrefix(t, "cd\t")
}

func cmdIsViewQuery(q string) bool {
	t := strings.TrimSpace(q)
	return t == "view" || strings.HasPrefix(t, "view ")
}

func cmdPathToken(q string, cd bool) string {
	if cd {
		t := strings.TrimSpace(q)
		if t == "cd" {
			return ""
		}
		return strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(q), "cd"))
	}
	trimmed := strings.TrimLeft(q, " \t")
	i := strings.LastIndexAny(trimmed, " \t")
	if i < 0 {
		return trimmed
	}
	return trimmed[i+1:]
}

func cmdLastToken(q string) string {
	return cmdPathToken(q, false)
}

func cmdPathLikeQuery(q string) bool {
	token := cmdLastToken(q)
	if token == "" {
		return false
	}
	if token == "." || token == ".." || token == "~" {
		return true
	}
	return strings.HasPrefix(token, "./") || strings.HasPrefix(token, "../") ||
		strings.HasPrefix(token, "~/") || strings.HasPrefix(token, "/") ||
		strings.Contains(token, "/")
}

// suggestRanked ranks every candidate with fzf's scoring and query syntax,
// then returns the page's source order. Path completion is a separate mode.
func (e *Engine) suggestRanked(ctx context.Context, scope models.Scope, cwd, q string, cd bool, tab string) ([]models.CatalogItem, int) {
	if cwd == "" {
		cwd = e.effectiveCwdOrEmpty(ctx, scope)
	}
	if items, scanned, ok := pathSuggestions(cwd, q, cd); ok {
		return items, scanned
	}
	query := cmdParseQuery(q)
	positive := query.positive()
	candidates := mergeCandidates(e.suggestCandidates(ctx, scope, cwd, tab))
	return rankCandidates(candidates, query, positive), len(candidates)
}

func rankCandidates(candidates []models.CatalogItem, query cmdQuery, positive bool) []models.CatalogItem {
	ranked := make([]models.CatalogItem, 0, len(candidates))
	for _, candidate := range candidates {
		score, spans, ok := query.cmdMatch(candidate.Command)
		if !ok {
			continue
		}
		candidate.Score = score
		candidate.Spans = spans
		ranked = append(ranked, candidate)
	}
	if positive {
		sort.SliceStable(ranked, func(i, j int) bool {
			if ranked[i].Score != ranked[j].Score {
				return ranked[i].Score > ranked[j].Score
			}
			return len([]rune(ranked[i].Command)) < len([]rune(ranked[j].Command))
		})
	}
	return ranked
}

// suggestCandidates lists every row the palette can offer, newest use first:
// this scope's runs, the host shell history, then workspace-declared commands.
func (e *Engine) suggestCandidates(ctx context.Context, scope models.Scope, cwd, tab string) []models.CatalogItem {
	rows := []models.CatalogItem{}
	dir, _ := e.scopeDir(scope)
	if dir != "" {
		for _, item := range e.recentRuns(dir, "") {
			if !tabMatches(item.Tab, tab) {
				item.RunID, item.Status, item.ExitCode, item.At, item.Tab = "", "", 0, "", ""
			}
			rows = append(rows, item)
		}
	}
	rows = append(rows, e.shellHistory()...)
	rows = append(rows, workspaceCommands(cwd)...)
	sort.SliceStable(rows, func(i, j int) bool {
		return cmdParseTime(rows[i].LastUsed).After(cmdParseTime(rows[j].LastUsed))
	})
	return rows
}

func mergeCandidates(rows []models.CatalogItem) []models.CatalogItem {
	byCommand := map[string]int{}
	out := make([]models.CatalogItem, 0, len(rows))
	for _, row := range rows {
		command := strings.TrimSpace(row.Command)
		if command == "" {
			continue
		}
		row.Command = command
		if idx, ok := byCommand[command]; ok {
			if out[idx].RunID == "" && row.RunID != "" {
				out[idx].RunID = row.RunID
				out[idx].Status = row.Status
				out[idx].ExitCode = row.ExitCode
				out[idx].At = row.At
				out[idx].Tab = row.Tab
			}
			if cmdParseTime(row.LastUsed).After(cmdParseTime(out[idx].LastUsed)) {
				out[idx].LastUsed = row.LastUsed
			}
			continue
		}
		byCommand[command] = len(out)
		out = append(out, row)
	}
	return out
}

func pathSuggestions(cwd, q string, cd bool) ([]models.CatalogItem, int, bool) {
	if cwd == "" {
		return nil, 0, false
	}
	view := cmdIsViewQuery(q)
	if !cd && !view && !cmdPathLikeQuery(q) {
		return nil, 0, false
	}
	items, scanned := pathEntriesCount(cwd, cmdPathToken(q, cd), !view)
	if cd && fuzzyMatch(q, "cd "+cmdtypes.CdMainFlag) {
		items = append([]models.CatalogItem{{Command: "cd " + cmdtypes.CdMainFlag, Source: "commands", Detail: "main checkout"}}, items...)
		scanned++
	}
	return items, scanned, true
}

func pathEntriesCount(cwd, token string, dirsOnly bool) ([]models.CatalogItem, int) {
	if cwd == "" {
		return nil, 0
	}
	parent, prefix, display := splitPathToken(token)
	dir := parent
	if dir == "" || dir == "." {
		dir = cwd
	} else if !filepath.IsAbs(dir) {
		dir = filepath.Join(cwd, filepath.FromSlash(parent))
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return nil, 0
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, 0
	}
	lower := strings.ToLower(prefix)
	showHidden := strings.HasPrefix(prefix, ".")
	scanned := 0
	var dirs, files []models.CatalogItem
	for _, entry := range entries {
		name := entry.Name()
		if name == "" || name == "." || name == ".." {
			continue
		}
		if strings.HasPrefix(name, ".") && !showHidden {
			continue
		}
		scanned++
		if lower != "" && !strings.HasPrefix(strings.ToLower(name), lower) {
			continue
		}
		path := joinDisplay(display, name)
		if entry.IsDir() {
			dirs = append(dirs, models.CatalogItem{Command: path, Source: "dir", Detail: "dir"})
			continue
		}
		if dirsOnly {
			continue
		}
		files = append(files, models.CatalogItem{Command: path, Source: "file", Detail: "file"})
	}
	sort.Slice(dirs, func(i, j int) bool { return dirs[i].Command < dirs[j].Command })
	sort.Slice(files, func(i, j int) bool { return files[i].Command < files[j].Command })
	out := append(dirs, files...)
	if len(out) > cmdtypes.PathSuggestMax {
		out = out[:cmdtypes.PathSuggestMax]
	}
	return out, scanned
}

func splitPathToken(token string) (parent, prefix, display string) {
	token = strings.ReplaceAll(strings.TrimSpace(token), "\\", "/")
	if token == "" {
		return ".", "", ""
	}
	if strings.HasSuffix(token, "/") {
		return strings.TrimSuffix(token, "/") + "/", "", token
	}
	i := strings.LastIndex(token, "/")
	if i < 0 {
		return ".", token, ""
	}
	return token[:i+1], token[i+1:], token[:i+1]
}

func joinDisplay(parent, name string) string {
	if parent == "" {
		return name
	}
	if strings.HasSuffix(parent, "/") {
		return parent + name
	}
	return parent + "/" + name
}

func fuzzyMatch(needle, hay string) bool {
	n := []rune(strings.ToLower(strings.TrimSpace(needle)))
	if len(n) == 0 {
		return true
	}
	i := 0
	for _, ch := range strings.ToLower(hay) {
		if ch == n[i] {
			i++
			if i >= len(n) {
				return true
			}
		}
	}
	return false
}
