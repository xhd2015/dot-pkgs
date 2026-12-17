package gitp2p

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Repo is one cache as the listing commands report it: the registry entry plus
// what the filesystem says about it now.
type Repo struct {
	Name       string `json:"name"`
	Path       string `json:"path"`
	Origin     string `json:"origin,omitempty"`
	Normalized string `json:"normalized,omitempty"`
	CreatedAt  string `json:"created_at,omitempty"`
	CreatedBy  string `json:"created_by,omitempty"`
	LastUsedAt string `json:"last_used_at,omitempty"`
	LastUser   string `json:"last_user,omitempty"`
	GitVersion string `json:"git_version,omitempty"`
	Baseline   string `json:"baseline,omitempty"`
	// Stale marks an entry whose directory is gone: the registry is a record, not
	// a promise, and a listing that hid this would look complete when it is not.
	Stale bool `json:"stale,omitempty"`
	// Error records why a repository could not be inspected.
	Error string `json:"error,omitempty"`
}

// Worktree is one entry of `git worktree list` for a cache.
type Worktree struct {
	Path     string `json:"path"`
	Head     string `json:"head,omitempty"`
	Branch   string `json:"branch,omitempty"`
	Detached bool   `json:"detached,omitempty"`
	Bare     bool   `json:"bare,omitempty"`
	Locked   bool   `json:"locked,omitempty"`
	Prunable bool   `json:"prunable,omitempty"`
	// Cache marks the cache repository itself, which git lists as the first
	// worktree of the group.
	Cache bool   `json:"cache,omitempty"`
	Owner *Owner `json:"owner,omitempty"`
}

// RepoWorktrees groups a repository's live worktrees with the registry entry it
// came from.
type RepoWorktrees struct {
	Repo
	Worktrees []Worktree `json:"worktrees,omitempty"`
}

// LoadRepos reads the registry.
func LoadRepos(cacheRoot string) ([]Repo, error) {
	if cacheRoot == "" {
		cacheRoot = "/work/repos"
	}
	if _, err := os.Stat(cacheRoot); err != nil {
		return nil, fmt.Errorf("gitp2p: cache root %s: %w", cacheRoot, err)
	}
	idx := loadIndex(cacheRoot)
	out := make([]Repo, 0, len(idx.Entries))
	seen := map[string]bool{}
	for _, rec := range idx.Entries {
		if rec.Path == "" || seen[rec.Path] {
			continue
		}
		seen[rec.Path] = true
		repo := Repo{
			Name:       firstNonEmptyString(rec.Name, filepath.Base(rec.Path)),
			Path:       rec.Path,
			Origin:     rec.Origin,
			Normalized: rec.Normalized,
			CreatedAt:  rec.CreatedAt,
			CreatedBy:  rec.CreatedBy,
			LastUsedAt: rec.LastUsedAt,
			LastUser:   rec.LastUser,
			GitVersion: rec.GitVersion,
			Baseline:   rec.Baseline,
		}
		if _, err := os.Stat(rec.Path); err != nil {
			repo.Stale = true
		}
		out = append(out, repo)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// ListWorktrees lists one cache's worktrees from git itself. The registry says
// where the cache came from; git says who is checked out of it right now, and
// only the second answer is worth trusting for worktrees.
func ListWorktrees(repo Repo) ([]Worktree, error) {
	out, err := gitOutputSafe(repo.Path, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, err
	}
	worktrees := parseWorktreeList(out)
	// A checkout is a repository of its own now, so git's list of the cache no
	// longer names it: the cache keeps the targets it materialised, and each of
	// them answers for itself.
	targets := readTargets(repo.Path)
	for _, target := range targets {
		if _, err := os.Stat(target); err != nil {
			continue
		}
		dup := false
		for _, wt := range worktrees {
			if samePath(wt.Path, target) {
				dup = true
				break
			}
		}
		if dup {
			continue
		}
		wt := Worktree{Path: target}
		if head, err := gitOutput(target, "rev-parse", "HEAD"); err == nil {
			wt.Head = strings.TrimSpace(head)
		}
		if branch, err := gitOutput(target, "symbolic-ref", "--short", "-q", "HEAD"); err == nil {
			wt.Branch = strings.TrimSpace(branch)
		} else {
			wt.Detached = true
		}
		worktrees = append(worktrees, wt)
	}
	for i := range worktrees {
		if samePath(worktrees[i].Path, repo.Path) {
			worktrees[i].Cache = true
		}
		if owner := readOwner(worktrees[i].Path); owner != nil {
			worktrees[i].Owner = owner
		}
	}
	return worktrees, nil
}

// targetsFile is where a cache remembers the checkouts it materialised: with a
// main checkout there is no git worktree registration to ask.
const targetsFile = "gitp2p-targets"

// readTargets lists the checkouts a cache has created.
func readTargets(cacheDir string) []string {
	data, err := os.ReadFile(filepath.Join(cacheDir, targetsFile))
	if err != nil {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || seen[line] {
			continue
		}
		seen[line] = true
		out = append(out, line)
	}
	return out
}

// recordTarget remembers that cacheDir serves a checkout at target.
func recordTarget(cacheDir, target string) {
	if cacheDir == "" || target == "" {
		return
	}
	for _, existing := range readTargets(cacheDir) {
		if samePath(existing, target) {
			return
		}
	}
	f, err := os.OpenFile(filepath.Join(cacheDir, targetsFile), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.WriteString(target + "\n")
}

// samePath compares two paths after resolving symlinks: git prints the real
// path, while the registry holds the one it was handed (/var vs /private/var on
// macOS, a symlinked home on a pod).
func samePath(a, b string) bool {
	if a == b {
		return true
	}
	resolve := func(p string) string {
		if resolved, err := filepath.EvalSymlinks(p); err == nil {
			return resolved
		}
		return filepath.Clean(p)
	}
	return resolve(a) == resolve(b)
}

// parseWorktreeList reads `git worktree list --porcelain`: blank-line separated
// blocks of "key value" lines.
func parseWorktreeList(data string) []Worktree {
	var out []Worktree
	var current *Worktree
	flush := func() {
		if current != nil && current.Path != "" {
			out = append(out, *current)
		}
		current = nil
	}
	for _, line := range strings.Split(data, "\n") {
		line = strings.TrimRight(line, "\r")
		if line == "" {
			flush()
			continue
		}
		key, value, _ := strings.Cut(line, " ")
		if key == "worktree" {
			flush()
			current = &Worktree{Path: value}
			continue
		}
		if current == nil {
			continue
		}
		switch key {
		case "HEAD":
			current.Head = value
		case "branch":
			current.Branch = strings.TrimPrefix(value, "refs/heads/")
		case "detached":
			current.Detached = true
		case "bare":
			current.Bare = true
		case "locked":
			current.Locked = true
		case "prunable":
			current.Prunable = true
		}
	}
	flush()
	return out
}

// readOwner reads the checkout that synced into a worktree, when it left a note.
// A bare cache or a worktree created by hand has no note, which is not an error.
func readOwner(worktreePath string) *Owner {
	gitDir, err := AbsGitDir(worktreePath)
	if err != nil {
		return nil
	}
	return ReadOwner(gitDir)
}

// gitOutputSafe runs git in dir with the ownership check disabled, which the
// caches need: they belong to the dev group and the server runs as root.
func gitOutputSafe(dir string, args ...string) (string, error) {
	out, err := gitOutput(dir, append([]string{"-c", "safe.directory=" + dir}, args...)...)
	if err != nil {
		return out, fmt.Errorf("git %s in %s: %v: %s", strings.Join(args, " "), dir, err, strings.TrimSpace(out))
	}
	return out, nil
}

// RepoLine renders one repository as a tree child line.
func RepoLine(repo Repo) string {
	origin := firstNonEmptyString(repo.Normalized, repo.Origin, "(no origin)")
	when := repo.CreatedAt
	if len(when) >= 16 {
		when = when[:16]
	}
	parts := []string{fmt.Sprintf("%-20s %-52s created %s", repo.Name, origin, when)}
	if repo.CreatedBy != "" {
		parts = append(parts, "by "+repo.CreatedBy)
	}
	if repo.LastUsedAt != "" && repo.LastUsedAt[:10] != repo.CreatedAt[:minInt(10, len(repo.CreatedAt))] {
		parts = append(parts, "last used "+repo.LastUsedAt[:minInt(16, len(repo.LastUsedAt))])
	}
	if repo.LastUser != "" && repo.LastUser != repo.CreatedBy {
		parts = append(parts, "last user "+repo.LastUser)
	}
	if repo.Stale {
		parts = append(parts, "stale (path gone)")
	}
	if repo.Error != "" {
		parts = append(parts, "error: "+repo.Error)
	}
	return strings.Join(parts, " ")
}

// WorktreeLine renders one worktree as a tree child line.
func WorktreeLine(wt Worktree) string {
	head := wt.Head
	if len(head) > 7 {
		head = head[:7]
	}
	where := wt.Path
	if wt.Cache {
		where = "cache  " + where
	}
	branch := wt.Branch
	if branch == "" && !wt.Bare {
		branch = "(detached)"
	}
	if wt.Bare {
		branch = "(bare)"
	}
	parts := []string{fmt.Sprintf("%-64s %-8s %s", where, head, branch)}
	if wt.Owner != nil && wt.Owner.Source != "" {
		parts = append(parts, "owner "+wt.Owner.Source)
	}
	if wt.Locked {
		parts = append(parts, "locked")
	}
	if wt.Prunable {
		parts = append(parts, "prunable")
	}
	return strings.Join(parts, "  ")
}

// Tree renders a list of children with tree(1)'s connectors, which is what these
// listings look like on the command line.
func Tree(root, rootLabel string, children []string) []string {
	lines := []string{root + "  " + rootLabel}
	for i, child := range children {
		connector := "├── "
		if i == len(children)-1 {
			connector = "└── "
		}
		lines = append(lines, connector+child)
	}
	return lines
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func firstNonEmptyString(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// ReposDocument is the JSON body of `tools repos list`.
type ReposDocument struct {
	Schema      int    `json:"schema"`
	Kind        string `json:"kind"`
	CollectedAt string `json:"collected_at"`
	CacheRoot   string `json:"cache_root"`
	Repos       []Repo `json:"repos"`
}

// ReposWorktreesDocument is the JSON body of `tools repos list-worktrees`.
type ReposWorktreesDocument struct {
	Schema      int             `json:"schema"`
	Kind        string          `json:"kind"`
	CollectedAt string          `json:"collected_at"`
	CacheRoot   string          `json:"cache_root"`
	Repos       []RepoWorktrees `json:"repos"`
}

// BuildReposDocument collects the registry listing.
func BuildReposDocument(cacheRoot string) (ReposDocument, error) {
	repos, err := LoadRepos(cacheRoot)
	if err != nil {
		return ReposDocument{}, err
	}
	return ReposDocument{
		Schema: 1, Kind: "repos.list", CollectedAt: time.Now().Format(time.RFC3339),
		CacheRoot: cacheRoot, Repos: repos,
	}, nil
}

// BuildWorktreesDocument lists every registered cache with its live worktrees.
// A repository that cannot be inspected keeps its error and does not stop the
// others: one broken directory should not hide seventeen good ones.
func BuildWorktreesDocument(cacheRoot string) (ReposWorktreesDocument, error) {
	repos, err := LoadRepos(cacheRoot)
	if err != nil {
		return ReposWorktreesDocument{}, err
	}
	doc := ReposWorktreesDocument{
		Schema: 1, Kind: "repos.worktrees", CollectedAt: time.Now().Format(time.RFC3339),
		CacheRoot: cacheRoot,
	}
	for _, repo := range repos {
		entry := RepoWorktrees{Repo: repo}
		if repo.Stale {
			entry.Error = "path does not exist"
		} else if worktrees, err := ListWorktrees(repo); err != nil {
			entry.Error = err.Error()
		} else {
			entry.Worktrees = worktrees
		}
		doc.Repos = append(doc.Repos, entry)
	}
	return doc, nil
}

// WriteJSON is the plain-JSON body of the non-streaming endpoints.
func WriteJSON(v any) ([]byte, error) {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}
