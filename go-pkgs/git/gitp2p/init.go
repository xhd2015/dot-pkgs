package gitp2p

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	userpkg "os/user"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"
)

// Path states of a remote checkout, reported by Facts.State.
const (
	StatePathMissing  = "missing"    // nothing there yet
	StatePathEmpty    = "empty"      // an empty directory
	StatePathRepo     = "repo"       // a git checkout (worktree or clone)
	StatePathNotEmpty = "not-a-repo" // exists with content, but is not a checkout
)

// HomeRequest asks which directory a user's "~" resolves to, so a client can
// derive a default remote path without guessing.
type HomeRequest struct {
	User string `json:"user"`
}

// HomeInfo is the answer.
type HomeInfo struct {
	User string `json:"user"`
	Home string `json:"home"`
}

// UserHome reports user's home directory (the server expands "~" for it).
func UserHome(user string) (HomeInfo, error) {
	info := HomeInfo{User: user}
	if user == "" {
		return info, fmt.Errorf("gitp2p: a user name is required")
	}
	home, err := homeDir(user)
	if err != nil {
		return info, err
	}
	info.Home = home
	return info, nil
}

// CacheRequest asks the server to find (or create) the cached repository that
// backs a checkout of originURL.
type CacheRequest struct {
	Origin   string `json:"origin"`   // the client's remote.origin.url
	Basename string `json:"basename"` // preferred directory name under the cache root
	Commit   string `json:"commit"`   // the commit the caller needs to have there
	User     string `json:"user"`     // whose home to report and whose checkout may be created
	Branch   string `json:"branch"`   // the branch the caller wants, recorded with a new cache
}

// CacheInfo is the answer: where the cache is, whether it was just created, the
// commit status and the tips the client can use to build a minimal bundle.
type CacheInfo struct {
	Origin    string   `json:"origin"`     // normalized origin used for matching
	Cache     string   `json:"cache"`      // absolute path of the cached repository
	Created   bool     `json:"created"`    // true when this call created it
	Reused    bool     `json:"reused"`     // true when an existing cache matched
	HasCommit bool     `json:"has_commit"` // whether Commit is already there
	Tips      []string `json:"tips,omitempty"`
	UserHome  string   `json:"user_home,omitempty"`
}

// InitRequest asks the server to make targetDir a worktree of cacheDir at commit.
type InitRequest struct {
	Cache   string `json:"cache"`
	Commit  string `json:"commit"`
	Branch  string `json:"branch"` // checked out branch; ignored when Detached is forced
	User    string `json:"user"`   // owner of the new worktree
	Target  string `json:"target"`
	Timeout int    `json:"timeout_ms,omitempty"`
}

// InitResult reports what EnsureWorktree did.
type InitResult struct {
	Path     string `json:"path"`
	Branch   string `json:"branch,omitempty"`
	Detached bool   `json:"detached,omitempty"`
	Created  bool   `json:"created"`
	// Warning explains a fallback, e.g. a branch that was already checked out.
	Warning string `json:"warning,omitempty"`
}

// NormalizeOrigin turns a remote URL into "host/owner/repo" so that the ssh and
// https spellings of the same repository match: git@github.com:x/y.git,
// ssh://git@github.com/x/y and https://github.com/x/y all normalize the same.
func NormalizeOrigin(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	if !strings.Contains(raw, "://") {
		// scp-like: [user@]host:path
		at := strings.Index(raw, "@")
		rest := raw
		if at >= 0 {
			rest = raw[at+1:]
		}
		if colon := strings.Index(rest, ":"); colon > 0 {
			host := strings.ToLower(rest[:colon])
			path := rest[colon+1:]
			raw = "ssh://" + host + "/" + strings.TrimPrefix(path, "/")
		}
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("gitp2p: parse origin %q: %w", raw, err)
	}
	host := strings.ToLower(u.Hostname())
	path := strings.Trim(u.Path, "/")
	path = strings.TrimSuffix(path, ".git")
	if host == "" || path == "" {
		return "", fmt.Errorf("gitp2p: cannot normalise origin %q", raw)
	}
	return host + "/" + path, nil
}

// cacheIndex is the small registry next to the cache root, so a lookup does not
// have to read every repository's config.
type cacheIndex struct {
	Version int           `json:"version"`
	Entries []cacheRecord `json:"entries"`
}

// cacheRecord is one repository cache: where it came from, when, and who asked
// for it. The registry exists so a machine can be restored from it — the caches
// themselves are just directories that a rebuilt pod loses.
type cacheRecord struct {
	Name       string `json:"name"`
	Path       string `json:"path"`
	Origin     string `json:"origin"`
	Normalized string `json:"normalized"`
	CreatedAt  string `json:"created_at"`
	CreatedBy  string `json:"created_by,omitempty"`
	LastUsedAt string `json:"last_used_at,omitempty"`
	LastUser   string `json:"last_user,omitempty"`
	GitVersion string `json:"git_version,omitempty"`
	Worktrees  int    `json:"worktrees,omitempty"`
	// Baseline is the branch the cache was created from, when the client named
	// one: restoring a cache starts by fetching it.
	Baseline string `json:"baseline,omitempty"`
}

// indexVersion is the registry format this build writes. Version 1 held only
// origin/normalized/path/created_at; a version 1 file still reads fine, its
// missing fields are simply empty.
const indexVersion = 2

func indexFile(cacheRoot string) string {
	return filepath.Join(cacheRoot, ".gitp2p-repos.json")
}

func indexLockFile(cacheRoot string) string {
	return filepath.Join(cacheRoot, ".gitp2p-repos.lock")
}

func loadIndex(cacheRoot string) cacheIndex {
	idx := cacheIndex{Version: indexVersion}
	b, err := os.ReadFile(indexFile(cacheRoot))
	if err != nil {
		return idx
	}
	if err := json.Unmarshal(b, &idx); err != nil {
		return cacheIndex{Version: indexVersion}
	}
	if idx.Version == 0 {
		idx.Version = 1
	}
	return idx
}

func saveIndex(cacheRoot string, idx cacheIndex) error {
	idx.Version = indexVersion
	b, err := json.MarshalIndent(idx, "", "  ")
	if err != nil {
		return err
	}
	// Write beside the target and rename: a reader never sees half a registry,
	// and a crashed writer leaves the previous one intact.
	tmp, err := os.CreateTemp(cacheRoot, ".gitp2p-repos-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(append(b, '\n')); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return err
	}
	if err := os.Chmod(name, 0o644); err != nil {
		os.Remove(name)
		return err
	}
	if err := os.Rename(name, indexFile(cacheRoot)); err != nil {
		os.Remove(name)
		return err
	}
	return nil
}

// withIndexLock runs fn while holding the registry lock: several users can sync
// at once, and each one reads the registry, adds its repository and writes it
// back — without the lock the last writer would drop the others.
func withIndexLock(cacheRoot string, fn func() error) error {
	if err := os.MkdirAll(cacheRoot, 0o775); err != nil {
		return err
	}
	lock, err := os.OpenFile(indexLockFile(cacheRoot), os.O_CREATE|os.O_RDWR, 0o664)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := lockFile(lock); err != nil {
		// A filesystem without flock (some network mounts) still gets the
		// write: losing an entry is better than failing a sync.
		return fn()
	}
	defer unlockFile(lock)
	return fn()
}

// repoOrigin reads a checkout's (or bare repository's) configured origin URL.
func repoOrigin(dir string) string {
	for _, cfg := range []string{filepath.Join(dir, ".git", "config"), filepath.Join(dir, "config")} {
		cmd := exec.Command("git", "config", "-f", cfg, "--get", "remote.origin.url")
		if out, err := cmd.Output(); err == nil {
			if v := strings.TrimSpace(string(out)); v != "" {
				return v
			}
		}
	}
	return ""
}

// LookupCache finds the cache repository for req.Origin under cacheRoot, or
// creates a new bare one named after req.Basename (with -1, -2 ... on collision).
func LookupCache(cacheRoot string, req CacheRequest) (CacheInfo, error) {
	info := CacheInfo{Origin: req.Origin}
	if req.User != "" {
		home, err := homeDir(req.User)
		if err != nil {
			return info, err
		}
		info.UserHome = home
	}
	normalized, err := NormalizeOrigin(req.Origin)
	if err != nil {
		return info, err
	}
	info.Origin = normalized

	if normalized == "" {
		// No origin to match on: fall back to the directory name, so a repository
		// without a remote still gets a cache it can share.
		base := sanitizeBasename(req.Basename)
		if base == "" {
			return info, fmt.Errorf("gitp2p: cannot name a cache without an origin url or a basename")
		}
		candidate := filepath.Join(cacheRoot, base)
		if isCheckout(candidate) || isBareRepo(candidate) {
			info.Cache = candidate
			info.Reused = true
			if req.Commit != "" {
				info.HasCommit = hasCommit(candidate, req.Commit)
			}
			info.Tips = cacheTips(candidate)
			return info, nil
		}
		target := uniqueCachePath(cacheRoot, base)
		if err := initBareCache(target, ""); err != nil {
			return info, err
		}
		info.Cache = target
		info.Created = true
		return info, nil
	}

	idx := loadIndex(cacheRoot)
	for _, rec := range idx.Entries {
		if rec.Normalized != normalized {
			continue
		}
		if _, err := os.Stat(rec.Path); err != nil {
			continue
		}
		info.Cache = rec.Path
		info.Reused = true
		markCacheUsed(cacheRoot, rec.Path, req.User)
		if req.Commit != "" {
			info.HasCommit = hasCommit(rec.Path, req.Commit)
		}
		info.Tips = cacheTips(rec.Path)
		return info, nil
	}

	// Not indexed yet: look at what is already on disk (repositories cloned by
	// other means) before creating anything.
	if dir, ok := scanForOrigin(cacheRoot, normalized); ok {
		info.Cache = dir
		info.Reused = true
		if req.Commit != "" {
			info.HasCommit = hasCommit(dir, req.Commit)
		}
		info.Tips = cacheTips(dir)
		recordCache(cacheRoot, idx, normalized, req.Origin, dir, false, req)
		return info, nil
	}

	// The directory is named after the repository the origin points at: that is
	// stable even when the local checkout is called something else. The
	// client-supplied basename is only a fallback.
	base := sanitizeBasename(path.Base(normalized))
	if base == "" {
		base = sanitizeBasename(req.Basename)
	}
	target := uniqueCachePath(cacheRoot, base)
	if err := initBareCache(target, req.Origin); err != nil {
		return info, err
	}
	info.Cache = target
	info.Created = true
	recordCache(cacheRoot, idx, normalized, req.Origin, target, true, req)
	return info, nil
}

// recordCache registers a cache, by path: a repository adopted from disk or
// created for the same origin updates its old entry instead of adding a second
// one for the same directory.
func recordCache(cacheRoot string, _ cacheIndex, normalized, rawOrigin, path string, created bool, req CacheRequest) {
	now := time.Now().Format(time.RFC3339)
	_ = withIndexLock(cacheRoot, func() error {
		idx := loadIndex(cacheRoot)
		rec := findRecord(idx, path)
		if rec == nil {
			idx.Entries = append(idx.Entries, cacheRecord{
				Name:       filepath.Base(path),
				Path:       path,
				Origin:     rawOrigin,
				Normalized: normalized,
				CreatedAt:  now,
				CreatedBy:  req.User,
				Baseline:   req.Branch,
				GitVersion: gitVersionString(),
			})
			rec = &idx.Entries[len(idx.Entries)-1]
		}
		if rec.Origin == "" {
			rec.Origin = rawOrigin
		}
		if rec.Normalized == "" {
			rec.Normalized = normalized
		}
		if rec.CreatedAt == "" {
			rec.CreatedAt = now
		}
		rec.LastUsedAt = now
		if req.User != "" {
			rec.LastUser = req.User
		}
		return saveIndex(cacheRoot, idx)
	})
}

// markCacheUsed refreshes last_used_at for a cache that was found through the
// registry: the entry itself does not change, only the evidence it is alive.
func markCacheUsed(cacheRoot, path, user string) {
	now := time.Now().Format(time.RFC3339)
	_ = withIndexLock(cacheRoot, func() error {
		idx := loadIndex(cacheRoot)
		rec := findRecord(idx, path)
		if rec == nil {
			return nil
		}
		// Rewriting the registry on every sync would be pure churn; minute
		// resolution is enough to tell "still used" from "abandoned".
		if sameMinute(rec.LastUsedAt, now) && (user == "" || rec.LastUser == user) {
			return nil
		}
		rec.LastUsedAt = now
		if user != "" {
			rec.LastUser = user
		}
		return saveIndex(cacheRoot, idx)
	})
}

func sameMinute(a, b string) bool {
	if len(a) < 16 || len(b) < 16 {
		return false
	}
	return a[:16] == b[:16]
}

// findRecord returns the entry for a cache path.
func findRecord(idx cacheIndex, path string) *cacheRecord {
	for i := range idx.Entries {
		if idx.Entries[i].Path == path {
			return &idx.Entries[i]
		}
	}
	return nil
}

// gitVersionString is the git this host runs, recorded with a new cache: a
// machine restored months later needs to know which git made it.
func gitVersionString() string {
	out, err := exec.Command("git", "--version").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(string(out)), "git version "))
}

func sanitizeBasename(name string) string {
	name = strings.TrimSpace(name)
	name = strings.TrimSuffix(name, ".git")
	name = strings.Trim(name, "/")
	if name == "" || name == "." || name == ".." {
		return ""
	}
	return name
}

// uniqueCachePath picks <root>/<base>, then <base>-1, <base>-2 ... until a path
// is free.
func uniqueCachePath(cacheRoot, base string) string {
	candidate := filepath.Join(cacheRoot, base)
	for i := 1; ; i++ {
		if _, err := os.Stat(candidate); os.IsNotExist(err) {
			return candidate
		}
		candidate = filepath.Join(cacheRoot, fmt.Sprintf("%s-%d", base, i))
	}
}

// scanForOrigin looks through the cache root for a repository whose origin
// matches, so checkouts cloned by other means are reused too.
func scanForOrigin(cacheRoot, normalized string) (string, bool) {
	entries, err := os.ReadDir(cacheRoot)
	if err != nil {
		return "", false
	}
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		dir := filepath.Join(cacheRoot, e.Name())
		origin := repoOrigin(dir)
		if origin == "" {
			continue
		}
		if n, err := NormalizeOrigin(origin); err == nil && n == normalized {
			return dir, true
		}
	}
	return "", false
}

// isBareRepo reports whether dir is a bare git repository.
func isBareRepo(dir string) bool {
	fi, err := os.Stat(filepath.Join(dir, "HEAD"))
	if err != nil || fi.IsDir() {
		return false
	}
	_, refErr := os.Stat(filepath.Join(dir, "refs"))
	_, cfgErr := os.Stat(filepath.Join(dir, "config"))
	return refErr == nil && cfgErr == nil
}

func initBareCache(path, origin string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if out, err := exec.Command("git", "init", "--bare", "--quiet", path).CombinedOutput(); err != nil {
		return fmt.Errorf("gitp2p: create cache %s: %v: %s", path, err, strings.TrimSpace(string(out)))
	}
	if origin != "" {
		cmd := exec.Command("git", append(safeDirArgs(path), "-C", path, "remote", "add", "origin", origin)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("gitp2p: set origin on %s: %v: %s", path, err, strings.TrimSpace(string(out)))
		}
	}
	// A freshly initialised bare repository gets a usable HEAD so worktree add
	// does not complain about an unborn branch.
	_ = exec.Command("git", append(safeDirArgs(path), "-C", path, "symbolic-ref", "HEAD", "refs/heads/master")...).Run()
	// The cache is created by the server's user and stays behind for the shared
	// group: hand it over now, so the first object git writes later is usable.
	fixCachePerms(path)
	return nil
}

func hasCommit(dir, commit string) bool {
	if commit == "" {
		return false
	}
	return exec.Command("git", append(safeDirArgs(dir), "-C", dir, "cat-file", "-e", commit+"^{commit}")...).Run() == nil
}

// cacheTips lists the object ids the cache already holds refs for; the client
// uses them as bundle prerequisites so only the missing commits travel.
func cacheTips(dir string) []string {
	out, err := exec.Command("git", append(safeDirArgs(dir), "-C", dir, "for-each-ref", "--format=%(objectname)")...).Output()
	if err != nil {
		return nil
	}
	seen := map[string]struct{}{}
	var tips []string
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if _, ok := seen[line]; ok {
			continue
		}
		seen[line] = struct{}{}
		tips = append(tips, line)
	}
	sort.Strings(tips)
	const limit = 200
	if len(tips) > limit {
		tips = tips[:limit]
	}
	return tips
}

// ShallowBoundaries lists the commits a shallow checkout treats as its history's
// roots. A bundle built there carries those commits without their parents, so the
// receiver has to be told the same boundaries or the fetch fails with "did not
// send all necessary objects".
func ShallowBoundaries(dir string) []string {
	out, err := gitOutput(dir, "rev-parse", "--git-path", "shallow")
	if err != nil {
		return nil
	}
	path := strings.TrimSpace(out)
	if path == "" {
		return nil
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(dir, path)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var out2 []string
	for _, line := range strings.Split(string(b), "\n") {
		if v := strings.TrimSpace(line); v != "" {
			out2 = append(out2, v)
		}
	}
	return out2
}

// FetchIntoCache imports a bundle into the cache repository. The bundle's refs
// are stored under refs/gitp2p/cache/* so they never clash with real branches.
// shallow are the boundaries the bundle was cut at (empty for a full history).
func FetchIntoCache(cacheDir, bundlePath string, shallow []string) error {
	if cacheDir == "" || bundlePath == "" {
		return fmt.Errorf("gitp2p: cache and bundle are required")
	}
	if out, err := exec.Command("git", append(safeDirArgs(cacheDir), "-C", cacheDir, "bundle", "verify", bundlePath)...).CombinedOutput(); err != nil {
		return fmt.Errorf("gitp2p: verify bundle: %v: %s", err, strings.TrimSpace(string(out)))
	}
	// Mark the cache shallow where the source was: the bundle cannot say it, and
	// without it the missing parents look like a broken pack.
	if len(shallow) > 0 {
		lines := strings.Join(shallow, "\n") + "\n"
		if err := os.WriteFile(filepath.Join(cacheDir, "shallow"), []byte(lines), 0o644); err != nil {
			return fmt.Errorf("gitp2p: mark the cache shallow: %w", err)
		}
	}
	// A bundle created without an explicit ref has a single head commit; fetch
	// every branch it carries and let git fast-forward nothing (bare cache).
	fetchArgs := append(safeDirArgs(cacheDir), "-C", cacheDir, "fetch", "--quiet", "--no-tags", bundlePath,
		"+refs/*:refs/gitp2p/cache/*")
	cmd := exec.Command("git", fetchArgs...)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("gitp2p: fetch bundle into cache: %v: %s", err, strings.TrimSpace(string(out)))
	}
	// The fetch just created pack and object directories as the server's user:
	// without this a group member cannot remove them (and so cannot remove the
	// cache).
	fixCachePerms(cacheDir)
	return nil
}

// EnsureWorktree makes targetDir a worktree of cacheDir at commit, on branch
// when that branch is free. A branch already checked out somewhere is not
// stolen: the worktree is created detached and a warning is reported.
// EnsureWorktree makes sure the target is a checkout of commit. The target is a
// **main checkout** — its own .git directory, its own config and hooks — not a
// linked worktree of a bare cache: a worktree's common config has core.bare=true,
// which forbids extensions.worktreeConfig and with it every tool that installs
// per-worktree hooks (lefthook, for one). The cache stays a bare object store; the
// checkout borrows its objects through .git/objects/info/alternates.
func EnsureWorktree(cacheDir string, req InitRequest) (InitResult, error) {
	res := InitResult{Path: req.Target, Branch: req.Branch}
	if cacheDir == "" || req.Target == "" || req.Commit == "" {
		return res, fmt.Errorf("gitp2p: cache, target and commit are required")
	}
	if !hasCommit(cacheDir, req.Commit) {
		return res, fmt.Errorf("gitp2p: commit %s is not in the cache %s", short(req.Commit), cacheDir)
	}

	// Finish any interrupted nesting before looking at the target.
	_ = RecoverNested(req.Target)

	if _, err := os.Stat(req.Target); err == nil {
		entries, readErr := os.ReadDir(req.Target)
		if readErr != nil {
			return res, readErr
		}
		if len(entries) > 0 {
			if isCheckout(req.Target) {
				// A linked worktree of the cache from an older gitp2p: turn it into
				// a main checkout, keeping its branch and commit.
				if isLinkedWorktree(req.Target) {
					converted, convErr := convertLegacyWorktree(cacheDir, req.Target, req.Commit, req.Branch)
					if convErr != nil {
						return res, convErr
					}
					res.Created = converted.Created
					res.Detached = converted.Detached
					res.Branch = converted.Branch
					recordTarget(cacheDir, req.Target)
					chownTree(req.Target, req.User)
					fixCachePerms(cacheDir)
					return res, nil
				}
				// Already a checkout: nothing to do, the caller continues with a
				// normal sync.
				res.Created = false
				return res, nil
			}
			// A directory holding only nested checkouts is a parent about to be
			// created over them; anything else is the user's own data.
			if !nestable(req.Target) {
				return res, fmt.Errorf("gitp2p: %s exists and is not a git checkout (%d entries); refusing to initialise over it", req.Target, len(entries))
			}
			nested, err := createNestedWorktree(cacheDir, req.Target, req.Commit, req.Branch)
			if err != nil {
				return res, err
			}
			res.Created = nested.Created
			res.Detached = nested.Detached
			res.Warning = nested.Warning
			if nested.Detached {
				res.Branch = ""
			}
			chownTree(req.Target, req.User)
			fixCachePerms(cacheDir)
			return res, nil
		}
	}
	if err := mkdirAllOwned(filepath.Dir(req.Target), req.User); err != nil {
		return res, err
	}
	if err := checkoutAt(cacheDir, req.Target, req.Commit, req.Branch, &res); err != nil {
		return res, err
	}
	res.Created = true
	recordTarget(cacheDir, req.Target)
	chownTree(req.Target, req.User)
	// The object store is shared: without group write, only root can add objects,
	// so a user's own `git fetch` into the checkout fails there too.
	fixCachePerms(cacheDir)
	return res, nil
}

// ensureMainCheckout converts a legacy linked worktree into a main checkout, and
// leaves anything else alone. It is the migration hook: a fact read or an apply on
// such a checkout runs it once, so an existing pod is fixed without a re-mirror.
func ensureMainCheckout(dir string) (bool, error) {
	if !isLinkedWorktree(dir) {
		return false, nil
	}
	common, err := linkedCommonDir(dir)
	if err != nil {
		return false, err
	}
	if _, err := convertLegacyWorktree(common, dir, "", ""); err != nil {
		return false, err
	}
	return true, nil
}

// linkedCommonDir answers the cache a linked worktree belongs to.
func linkedCommonDir(dir string) (string, error) {
	out, err := gitOutput(dir, "rev-parse", "--git-common-dir")
	if err != nil {
		return "", err
	}
	common := strings.TrimSpace(out)
	if common == "" {
		return "", fmt.Errorf("gitp2p: %s has no common git dir", dir)
	}
	if !filepath.IsAbs(common) {
		common = filepath.Join(dir, common)
	}
	return filepath.Clean(common), nil
}

// isLinkedWorktree reports whether dir is a worktree of another repository: its
// .git is a file pointing at the common git directory.
func isLinkedWorktree(dir string) bool {
	fi, err := os.Stat(filepath.Join(dir, ".git"))
	return err == nil && !fi.IsDir()
}

// checkoutAt materialises a main checkout at path from the cache's objects: git
// init, an alternates entry pointing at the cache (so no object is copied), and a
// checkout of commit on branch (detached when none is asked for).
func checkoutAt(cacheDir, path, commit, branch string, res *InitResult) error {
	if err := os.MkdirAll(path, 0o755); err != nil {
		return err
	}
	if _, err := gitOutput(path, "init", "-q"); err != nil {
		return fmt.Errorf("gitp2p: init %s: %w", path, err)
	}
	if err := addAlternate(path, cacheDir); err != nil {
		return err
	}
	// Keep the cache's origin so the checkout is a normal clone as far as git and
	// every tool reading remote.origin.url is concerned.
	if origin := cacheOrigin(cacheDir); origin != "" {
		_, _ = gitOutput(path, "remote", "add", "origin", origin)
	}
	// With the alternates entry in place the objects are already reachable: the
	// checkout needs no fetch.
	if branch != "" {
		if out, err := gitOutput(path, "checkout", "-q", "-f", "-B", branch, commit); err != nil {
			return fmt.Errorf("gitp2p: checkout %s (%s): %v %s", path, branch, err, strings.TrimSpace(out))
		}
	} else {
		if out, err := gitOutput(path, "checkout", "-q", "-f", "--detach", commit); err != nil {
			return fmt.Errorf("gitp2p: checkout %s: %v %s", path, err, strings.TrimSpace(out))
		}
		res.Detached = true
		res.Branch = ""
	}
	// A freshly checked-out tree has its index stamped in the same second as
	// every file, so git treats all entries as racily clean and the snapshot the
	// caller asks for next re-hashes the whole tree (1.9 s instead of 0.2 s on a
	// 20k-file checkout). Settling the index here costs a few milliseconds.
	_, _ = gitOutput(path, "update-index", "--refresh")
	return nil
}

// addAlternate makes path's repository read objects from the shared cache.
func addAlternate(path, cacheDir string) error {
	objects, err := cacheObjectsDir(cacheDir)
	if err != nil {
		return err
	}
	info := filepath.Join(path, ".git", "objects", "info")
	if err := os.MkdirAll(info, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(info, "alternates"), []byte(objects+"\n"), 0o644)
}

// cacheObjectsDir answers where a cache keeps its objects: the bare layout the
// cache is created with, or a plain clone's .git/objects when a repository cloned
// by other means is adopted as a cache.
func cacheObjectsDir(cacheDir string) (string, error) {
	for _, candidate := range []string{filepath.Join(cacheDir, "objects"), filepath.Join(cacheDir, ".git", "objects")} {
		if fi, err := os.Stat(candidate); err == nil && fi.IsDir() {
			return filepath.Abs(candidate)
		}
	}
	return "", fmt.Errorf("gitp2p: cache %s has no objects directory", cacheDir)
}

// cacheOrigin answers the origin url the cache was created for.
func cacheOrigin(cacheDir string) string {
	out, err := gitOutput(cacheDir, "config", "--get", "remote.origin.url")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

// convertLegacyWorktree turns a linked worktree of an older gitp2p into a main
// checkout: the .git file goes, its registration is pruned from the cache, and the
// directory becomes its own repository on the same branch and commit.
func convertLegacyWorktree(cacheDir, target, commit, branch string) (InitResult, error) {
	res := InitResult{Path: target, Branch: branch}
	head := commit
	if out, err := gitOutput(target, "rev-parse", "HEAD"); err == nil && strings.TrimSpace(out) != "" {
		head = strings.TrimSpace(out)
	}
	if branch == "" {
		if out, err := gitOutput(target, "symbolic-ref", "--short", "-q", "HEAD"); err == nil {
			branch = strings.TrimSpace(out)
		}
	}
	if err := os.Remove(filepath.Join(target, ".git")); err != nil && !os.IsNotExist(err) {
		return res, fmt.Errorf("gitp2p: detach %s: %w", target, err)
	}
	_, _ = gitOutput(cacheDir, "worktree", "prune")
	if err := checkoutAt(cacheDir, target, head, branch, &res); err != nil {
		return res, err
	}
	res.Created = true
	return res, nil
}

// missingParents lists dir and the ancestors of dir that do not exist yet, so a
// caller can tell what it is about to create.
func missingParents(dir string) []string {
	var missing []string
	for p := filepath.Clean(dir); ; p = filepath.Dir(p) {
		if _, err := os.Stat(p); err == nil {
			break
		}
		missing = append(missing, p)
		if next := filepath.Dir(p); next == p {
			break
		}
	}
	return missing
}

// mkdirAllOwned creates dir with its missing parents and hands the levels it
// created to user.
//
// A checkout usually sits a few levels below the user's home, and those levels
// are created here by the server: root-owned directories would leave the user
// unable to create anything next to their own checkout. Only the levels made
// here are touched: an existing directory (their home, a project folder) never
// changes owner.
func mkdirAllOwned(dir, user string) error {
	created := missingParents(dir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for _, p := range created {
		chownPath(p, user)
	}
	return nil
}

// chownPath changes one path's ownership to user, best effort.
func chownPath(path, user string) {
	if user == "" {
		return
	}
	u, err := userpkg.Lookup(user)
	if err != nil {
		return
	}
	uid, gid := parseID(u.Uid), parseID(u.Gid)
	if uid < 0 || gid < 0 {
		return
	}
	_ = os.Chown(path, uid, gid)
}

// worktreeAdminDir reports the per-worktree git directory of a checkout (the one
// holding HEAD/index/logs), or "" when it cannot be determined.
func worktreeAdminDir(dir string) string {
	out, err := gitOutput(dir, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return ""
	}
	p := strings.TrimSpace(out)
	if p == "" {
		return ""
	}
	if !filepath.IsAbs(p) {
		abs, absErr := filepath.Abs(filepath.Join(dir, p))
		if absErr != nil {
			return ""
		}
		p = abs
	}
	return p
}

// makeGroupWritable grants the group write access to the cache, so every member
// of the shared group (the /work/repos contract) can add objects and worktree
// bookkeeping. Best effort: a cache that refuses is not a reason to fail a sync.
// fixCachePerms makes a cache usable by the whole shared group.
//
// The server runs as root, so everything git writes into a cache — objects,
// reflogs, new ref directories — is root-owned; a group member then cannot even
// remove the cache, because removing needs write on the directory holding each
// entry. This hands the tree to the cache's group and gives it group write, with
// the setgid bit on directories so what git creates later inherits the group.
//
// Entries that already satisfy that are left untouched: on a cache with hundreds
// of thousands of objects the walk is the cost, so it must not chmod — and bump
// ctimes — over what it does not have to.
func fixCachePerms(root string) {
	if root == "" {
		return
	}
	gid := sharedCacheGid(root)
	if gid < 0 {
		return
	}
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		info, statErr := d.Info()
		if statErr != nil {
			return nil
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return nil
		}
		perm := info.Mode().Perm()
		var fm os.FileMode
		needChmod := false
		if d.IsDir() {
			// The setgid bit is os.ModeSetgid in a FileMode, not 0o2000: keeping it
			// is what makes objects git creates later inherit the shared group.
			fm = perm | 0o770 | os.ModeSetgid
			needChmod = perm&0o070 != 0o070 || info.Mode()&os.ModeSetgid == 0
		} else {
			fm = perm | 0o660
			needChmod = perm&0o060 != 0o060
		}
		if needChmod {
			_ = os.Chmod(p, fm)
		}
		if st, ok := info.Sys().(*syscall.Stat_t); ok && int(st.Gid) != gid {
			_ = os.Lchown(p, -1, gid)
		}
		return nil
	})
}

// sharedCacheGid is the group the cache tree belongs to: its own when that is a
// real group, otherwise the shared root's (a cache git just created may still be
// root:root). -1 means neither could be read.
func sharedCacheGid(root string) int {
	if gid := pathGid(root); gid > 0 {
		return gid
	}
	if gid := pathGid(filepath.Dir(root)); gid >= 0 {
		return gid
	}
	return -1
}

func pathGid(path string) int {
	fi, err := os.Stat(path)
	if err != nil {
		return -1
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return -1
	}
	return int(st.Gid)
}

// isCheckout reports whether dir is a git checkout (worktree or clone).
func isCheckout(dir string) bool {
	if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
		return true
	}
	return false
}

// chownTree hands dir to user, best effort (the server usually runs as root).
func chownTree(dir, user string) {
	if user == "" {
		return
	}
	home, err := homeDir(user)
	if err != nil {
		return
	}
	_ = home
	ownershipApply(dir, user)
}

// ownershipApply changes ownership of dir and everything below it to user.
func ownershipApply(dir, user string) {
	u, err := userpkg.Lookup(user)
	if err != nil {
		return
	}
	uid, gid := parseID(u.Uid), parseID(u.Gid)
	if uid < 0 || gid < 0 {
		return
	}
	_ = filepath.WalkDir(dir, func(p string, _ os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		_ = os.Chown(p, uid, gid)
		return nil
	})
}

func parseID(s string) int {
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			return -1
		}
		n = n*10 + int(r-'0')
	}
	return n
}

// CleanStaleBundles removes the bundle files a previous run left in the temp dir:
// a request cut in half (a restart, a kill) does not get to run its cleanup, and
// a first cache fill leaves hundreds of megabytes behind.
func CleanStaleBundles() int {
	removed := 0
	for _, pattern := range []string{"gitp2p-*.bundle", "gitp2p-sync-*.bundle", "gitp2p-cache-*.bundle"} {
		matches, _ := filepath.Glob(filepath.Join(os.TempDir(), pattern))
		for _, path := range matches {
			if err := os.Remove(path); err == nil {
				removed++
			}
		}
	}
	return removed
}
