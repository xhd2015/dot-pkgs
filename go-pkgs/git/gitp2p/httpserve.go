package gitp2p

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// HTTPOptions configures NewHTTPHandler.
type HTTPOptions struct {
	// Repos are the only path prefixes the handler will serve. Anything else
	// is refused with 403, so the handler can never become a general file
	// reader for the host.
	Repos []string
	// GitBin defaults to "git".
	GitBin string
	// MaxBundleBytes caps an uploaded sync bundle (0 means 64 MiB).
	MaxBundleBytes int64
	// CacheRoot is where cached repositories live (default /work/repos). Each
	// cache backs any number of worktrees.
	CacheRoot string
	// Warnf receives non-fatal diagnostics; nil writes to stderr.
	Warnf func(format string, args ...any)
}

// NewHTTPHandler serves git's smart-HTTP protocol for repositories under the
// configured roots, by piping requests to `git upload-pack --stateless-rpc`.
//
// The caller mounts it under an authenticated prefix (ai-critic mounts it at
// /api/gitp2p/ behind its bearer-token middleware). The repository travels in
// the path as EncodeRepo(absolute path), never in the query, because git
// appends its own endpoints to the path it was given:
//
//	GET  PREFIX/ENC/info/refs?service=git-upload-pack
//	POST PREFIX/ENC/git-upload-pack
//	POST PREFIX/ENC/sync            (body: a git bundle)
//
// A client therefore uses `git fetch HOSTPREFIX/ENC SHA`.
func NewHTTPHandler(opts HTTPOptions) http.Handler {
	if opts.GitBin == "" {
		opts.GitBin = "git"
	}
	if opts.MaxBundleBytes <= 0 {
		opts.MaxBundleBytes = 64 << 20
	}
	if opts.CacheRoot == "" {
		opts.CacheRoot = "/work/repos"
	}
	if opts.Warnf == nil {
		opts.Warnf = func(format string, args ...any) {
			fmt.Fprintf(os.Stderr, "warning: "+format+"\n", args...)
		}
	}
	return &handler{opts: opts}
}

type handler struct{ opts HTTPOptions }

// syncLocks serialises syncs per checkout: two concurrent applies would fight
// over the same index and working tree.
var syncLocks sync.Map // map[string]*sync.Mutex

// lockCheckout takes the sync lock for dir and returns its release function, or
// false when another sync is already running there.
func lockCheckout(dir string) (func(), bool) {
	value, _ := syncLocks.LoadOrStore(dir, &sync.Mutex{})
	mu := value.(*sync.Mutex)
	if !mu.TryLock() {
		return nil, false
	}
	return mu.Unlock, true
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Cache endpoints carry no repository in the path: they manage the caches
	// themselves (lookup by origin, import objects).
	switch {
	case strings.HasSuffix(r.URL.Path, "/_cache/lookup"):
		h.serveCacheLookup(w, r)
		return
	case strings.HasSuffix(r.URL.Path, "/_cache/home"):
		h.serveCacheHome(w, r)
		return
	case strings.HasSuffix(r.URL.Path, "/_cache/fetch"):
		h.serveCacheFetch(w, r)
		return
	// Repository registry endpoints: the cache root is the subject, so these
	// carry no repository in the path either.
	case strings.HasSuffix(r.URL.Path, "/_repos/list"):
		h.serveReposList(w, r, false)
		return
	case strings.HasSuffix(r.URL.Path, "/_repos/list/stream"):
		h.serveReposList(w, r, true)
		return
	case strings.HasSuffix(r.URL.Path, "/_repos/worktrees"):
		h.serveRepoWorktrees(w, r, false)
		return
	case strings.HasSuffix(r.URL.Path, "/_repos/worktrees/stream"):
		h.serveRepoWorktrees(w, r, true)
		return
	}

	encoded, kind, ok := splitEndpoint(r.URL.Path)
	if !ok {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}

	// A sync updates the checkout itself, so it needs the working tree, while
	// the git protocol endpoints need the git directory. The worktree handlers
	// resolve the path themselves: they only learn which user to expand "~" for
	// after reading their request body.
	if kind == endpointSync || kind == endpointSyncStream || kind == endpointFacts ||
		kind == endpointInit || kind == endpointInitStream || kind == endpointClaim {
		switch kind {
		case endpointFacts:
			h.serveFacts(w, r, encoded)
		case endpointInit:
			h.serveInit(w, r, encoded)
		case endpointInitStream:
			h.serveInitStream(w, r, encoded)
		case endpointClaim:
			h.serveClaim(w, r, encoded)
		case endpointSyncStream:
			h.serveSyncStream(w, r, encoded)
		default:
			h.serveSync(w, r, encoded)
		}
		return
	}

	gitDir, err := h.resolveRepo(encoded)
	if err != nil {
		writeResolveError(w, err)
		return
	}

	switch kind {
	case endpointInfoRefs:
		if svc := r.URL.Query().Get("service"); svc != "git-upload-pack" {
			http.Error(w, "unsupported service", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/x-git-upload-pack-advertisement")
		w.Header().Set("Cache-Control", "no-cache")
		announce := "# service=git-upload-pack\n"
		fmt.Fprintf(w, "%04x%s0000", len(announce)+4, announce)
		h.run(w, gitDir, true, nil)
		return
	}

	w.Header().Set("Content-Type", "application/x-git-upload-pack-result")
	w.Header().Set("Cache-Control", "no-cache")
	h.run(w, gitDir, false, r.Body)
}

// serveFacts reports the checkout's state. The client sends its own ignore set
// so the server can merge both sides' rules and answer the effective set both
// of them must use.
func (h *handler) serveFacts(w http.ResponseWriter, r *http.Request, encoded string) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req FactsRequest
	body := io.LimitReader(r.Body, 4<<20)
	if err := json.NewDecoder(body).Decode(&req); err != nil && err != io.EOF {
		http.Error(w, "invalid facts request: "+err.Error(), http.StatusBadRequest)
		return
	}
	path, err := h.resolvePathAs(encoded, req.User)
	if err != nil {
		writeResolveError(w, err)
		return
	}
	if state := PathState(path); state != StatePathRepo {
		// Not a checkout (yet): the client decides whether to initialise it.
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(Facts{Path: path, State: state})
		return
	}
	// A linked worktree of an older gitp2p becomes a main checkout here: a fact
	// read is the first thing every status and sync does, so an existing pod is
	// migrated without anyone asking for it.
	if converted, convErr := ensureMainCheckout(path); convErr != nil {
		h.opts.Warnf("gitp2p: convert %s from its cache: %v", path, convErr)
	} else if converted && req.User != "" {
		chownTree(path, req.User)
		chownTree(filepath.Join(path, ".git"), req.User)
	}
	facts, err := ServerFacts(path, req)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(facts); err != nil {
		h.opts.Warnf("gitp2p: write facts response: %v", err)
	}
}

// serveReposList reports the registry: every cache this host knows about, where
// it came from and when. It is the record a rebuilt machine is restored from.
func (h *handler) serveReposList(w http.ResponseWriter, r *http.Request, stream bool) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	cacheRoot := h.opts.CacheRoot
	doc, err := BuildReposDocument(cacheRoot)
	if err != nil {
		writeEndpointError(w, stream, err)
		return
	}
	if !stream {
		writeJSONResponse(w, doc)
		return
	}
	events := newSSEResponse(w)
	if events == nil {
		http.Error(w, "streaming not supported", http.StatusInternalServerError)
		return
	}
	children := make([]string, 0, len(doc.Repos))
	for _, repo := range doc.Repos {
		children = append(children, RepoLine(repo))
	}
	for _, line := range Tree(doc.CacheRoot, fmt.Sprintf("%d repo(s)", len(doc.Repos)), children) {
		events.log(line)
	}
	stale, noOrigin := 0, 0
	for _, repo := range doc.Repos {
		if repo.Stale {
			stale++
		}
		if repo.Origin == "" && repo.Normalized == "" {
			noOrigin++
		}
	}
	events.log(fmt.Sprintf("state   %d repo(s) · %d stale · %d without origin", len(doc.Repos), stale, noOrigin))
	events.done(doc)
}

// serveRepoWorktrees reports the registry merged with what git says right now:
// the registry knows where a cache came from, only git knows who is checked out.
func (h *handler) serveRepoWorktrees(w http.ResponseWriter, r *http.Request, stream bool) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	cacheRoot := h.opts.CacheRoot
	repos, err := LoadRepos(cacheRoot)
	if err != nil {
		writeEndpointError(w, stream, err)
		return
	}
	var events *sseResponse
	if stream {
		events = newSSEResponse(w)
		if events == nil {
			http.Error(w, "streaming not supported", http.StatusInternalServerError)
			return
		}
	}
	doc := ReposWorktreesDocument{
		Schema: 1, Kind: "repos.worktrees", CollectedAt: time.Now().Format(time.RFC3339),
		CacheRoot: cacheRoot,
	}
	totalWorktrees, prunable, locked, failed := 0, 0, 0, 0
	for i, repo := range repos {
		entry := RepoWorktrees{Repo: repo}
		children := []string{}
		switch {
		case repo.Stale:
			entry.Error = "path does not exist"
		default:
			worktrees, err := ListWorktrees(repo)
			if err != nil {
				entry.Error = err.Error()
			} else {
				entry.Worktrees = worktrees
				for _, wt := range worktrees {
					children = append(children, WorktreeLine(wt))
					if !wt.Cache {
						totalWorktrees++
					}
					if wt.Prunable {
						prunable++
					}
					if wt.Locked {
						locked++
					}
				}
			}
		}
		if entry.Error != "" {
			failed++
		}
		doc.Repos = append(doc.Repos, entry)
		if events != nil {
			prefix := "├── "
			if i == len(repos)-1 {
				prefix = "└── "
			}
			events.log(prefix + RepoLine(repo))
			for j, child := range children {
				connector := "│   ├── "
				if i == len(repos)-1 {
					connector = "    ├── "
				}
				if j == len(children)-1 {
					if i == len(repos)-1 {
						connector = "    └── "
					} else {
						connector = "│   └── "
					}
				}
				events.log(connector + child)
			}
			if entry.Error != "" {
				connector := "│   └── "
				if i == len(repos)-1 {
					connector = "    └── "
				}
				events.log(connector + "error: " + entry.Error)
			}
		}
	}
	if events != nil {
		events.log(fmt.Sprintf("state   %d repo(s) · %d worktree(s) · %d prunable · %d locked%s",
			len(doc.Repos), totalWorktrees, prunable, locked, failedSuffix(failed)))
		events.done(doc)
		return
	}
	writeJSONResponse(w, doc)
}

// failedSuffix keeps the state line honest about repositories that could not be
// inspected, without making the whole listing fail.
func failedSuffix(failed int) string {
	if failed == 0 {
		return ""
	}
	return fmt.Sprintf(" · %d error(s)", failed)
}

func writeJSONResponse(w http.ResponseWriter, doc any) {
	body, err := WriteJSON(doc)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(body)
}

// writeEndpointError answers in the shape the caller asked for: an SSE error
// frame for a stream, a JSON error otherwise.
func writeEndpointError(w http.ResponseWriter, stream bool, err error) {
	if stream {
		if events := newSSEResponse(w); events != nil {
			events.fail(err.Error(), false)
		}
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusInternalServerError)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}

// serveCacheHome answers where "~" points for a user, so the client can default
// a remote path instead of hardcoding a layout.
func (h *handler) serveCacheHome(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req HomeRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		http.Error(w, "invalid home request: "+err.Error(), http.StatusBadRequest)
		return
	}
	info, err := UserHome(req.User)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(info)
}

// serveCacheLookup finds or creates the cache repository for an origin url.
func (h *handler) serveCacheLookup(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req CacheRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		http.Error(w, "invalid cache request: "+err.Error(), http.StatusBadRequest)
		return
	}
	info, err := LookupCache(h.opts.CacheRoot, req)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	// The cache root must stay inside the served roots.
	if _, err := h.validatePath(info.Cache); err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(info); err != nil {
		h.opts.Warnf("gitp2p: write cache lookup response: %v", err)
	}
}

// serveCacheFetch imports a bundle (multipart: meta + bundle) into a cache.
func (h *handler) serveCacheFetch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		http.Error(w, "expected multipart/form-data with meta and bundle parts", http.StatusBadRequest)
		return
	}
	tmp, err := os.CreateTemp("", "gitp2p-cache-*.bundle")
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	bundlePath := tmp.Name()
	defer os.Remove(bundlePath)

	var meta struct {
		Cache   string   `json:"cache"`
		Shallow []string `json:"shallow,omitempty"`
	}
	reader, err := r.MultipartReader()
	if err != nil {
		http.Error(w, "invalid multipart body: "+err.Error(), http.StatusBadRequest)
		return
	}
	var gotMeta, gotBundle bool
	for {
		part, nextErr := reader.NextPart()
		if nextErr == io.EOF {
			break
		}
		if nextErr != nil {
			http.Error(w, "invalid multipart body: "+nextErr.Error(), http.StatusBadRequest)
			return
		}
		switch part.FormName() {
		case "meta":
			if decErr := json.NewDecoder(io.LimitReader(part, 1<<20)).Decode(&meta); decErr != nil {
				http.Error(w, "invalid meta part: "+decErr.Error(), http.StatusBadRequest)
				return
			}
			gotMeta = true
		case "bundle":
			// A cache is filled with a repository's whole history the first time,
			// which is not the size of a sync delta: the cache import gets its own,
			// larger cap (the body is streamed to a file, not held in memory).
			limit := h.opts.MaxBundleBytes
			if limit < maxCacheBundleBytes {
				limit = maxCacheBundleBytes
			}
			n, copyErr := io.Copy(tmp, io.LimitReader(part, limit+1))
			if copyErr != nil {
				http.Error(w, copyErr.Error(), http.StatusInternalServerError)
				return
			}
			if n > limit {
				http.Error(w, fmt.Sprintf("bundle exceeds %d bytes", limit), http.StatusRequestEntityTooLarge)
				return
			}
			gotBundle = true
		}
	}
	if err := tmp.Close(); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if !gotMeta || !gotBundle {
		http.Error(w, "meta and bundle parts are required", http.StatusBadRequest)
		return
	}

	cache, err := h.validatePath(meta.Cache)
	if err != nil {
		writeResolveError(w, err)
		return
	}
	if _, statErr := os.Stat(filepath.Join(cache, "config")); statErr != nil && !isCheckout(cache) {
		http.Error(w, "not a cache repository", http.StatusNotFound)
		return
	}
	if err := FetchIntoCache(cache, bundlePath, meta.Shallow); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"cache": cache})
}

// serveClaim records which checkout owns a worktree. It is how a sync that
// changes nothing still claims the target, and how a second agent learns the
// worktree is taken.
func (h *handler) serveClaim(w http.ResponseWriter, r *http.Request, encoded string) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Owner
		User string `json:"user,omitempty"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		http.Error(w, "invalid claim request: "+err.Error(), http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(req.Source) == "" {
		http.Error(w, "a claim needs a source path", http.StatusBadRequest)
		return
	}
	dir, err := h.resolveWorktreeAs(encoded, req.User)
	if err != nil {
		writeResolveError(w, err)
		return
	}
	unlock, acquired := lockCheckout(dir)
	if !acquired {
		http.Error(w, "another sync is already running on this checkout", http.StatusConflict)
		return
	}
	defer unlock()

	gitDir, err := AbsGitDir(dir)
	if err != nil {
		writeResolveError(w, fmt.Errorf("%s is not a git checkout", dir))
		return
	}
	this := Owner{Source: req.Source, OwnerID: req.OwnerID, Host: req.Host, User: req.User}
	if err := CheckOwner(gitDir, dir, this); err != nil {
		writeMappingError(w, err)
		return
	}
	if err := WriteOwner(gitDir, this); err != nil {
		http.Error(w, "record mapping: "+err.Error(), http.StatusInternalServerError)
		return
	}
	// The claim runs as the server's user, after the apply has already handed the
	// checkout back: without this the record is the one root-owned file left in
	// the user's .git (and their next `git status` reads it as root-written).
	chownPath(filepath.Join(gitDir, ownerFile), req.User)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"owner": ReadOwner(gitDir)})
}

// maxCacheBundleBytes is the import cap for one cache fetch: a repository's full
// history, not a sync delta.
const maxCacheBundleBytes = 1 << 30

// writeMappingError answers 409 with the owner details, so the client can print
// who holds the worktree instead of a bare "already in use".
func writeMappingError(w http.ResponseWriter, err error) {
	var me *MappingError
	if !errors.As(err, &me) {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusConflict)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error":   "mapped to another checkout",
		"remote":  me.Remote,
		"owner":   me.Owner,
		"this":    me.This,
		"git_dir": me.GitDir,
	})
}

// serveInit turns an empty or missing path into a worktree of a cache repository.
func (h *handler) serveInit(w http.ResponseWriter, r *http.Request, encoded string) {
	h.serveInitWith(w, r, encoded, false)
}

// serveInitStream is the init request answered with Server-Sent Events: the
// worktree step arrives as soon as it exists, before the rest of the sync asks
// the checkout for its state.
func (h *handler) serveInitStream(w http.ResponseWriter, r *http.Request, encoded string) {
	h.serveInitWith(w, r, encoded, true)
}

func (h *handler) serveInitWith(w http.ResponseWriter, r *http.Request, encoded string, stream bool) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req InitRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		http.Error(w, "invalid init request: "+err.Error(), http.StatusBadRequest)
		return
	}
	target, err := h.resolvePathAs(encoded, req.User)
	if err != nil {
		writeResolveError(w, err)
		return
	}
	req.Target = target

	cache, err := h.validatePath(req.Cache)
	if err != nil {
		writeResolveError(w, err)
		return
	}
	req.Cache = cache

	unlock, acquired := lockCheckout(target)
	if !acquired {
		http.Error(w, "another sync is already running on this checkout", http.StatusConflict)
		return
	}
	defer unlock()

	var events *sseResponse
	if stream {
		events = newSSEResponse(w)
		if events == nil {
			http.Error(w, "streaming not supported", http.StatusInternalServerError)
			return
		}
	}
	res, err := EnsureWorktree(cache, req)
	if err != nil {
		if events != nil {
			events.fail(err.Error(), false)
			return
		}
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	if events != nil {
		events.step("worktree", map[string]any{
			"path":     res.Path,
			"branch":   res.Branch,
			"detached": res.Detached,
			"created":  res.Created,
			"warning":  res.Warning,
		})
		events.done(res)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(res)
}

// serveSync accepts a multipart request: a "meta" JSON part describing where to
// land and one "bundle" part holding the git objects.
func (h *handler) serveSync(w http.ResponseWriter, r *http.Request, encoded string) {
	h.serveSyncWith(w, r, encoded, false)
}

// serveSyncStream is the same request as serveSync, answered with Server-Sent
// Events: the steps of the apply arrive as they happen, the last frame carries
// the document the JSON endpoint returns.
func (h *handler) serveSyncStream(w http.ResponseWriter, r *http.Request, encoded string) {
	h.serveSyncWith(w, r, encoded, true)
}

func (h *handler) serveSyncWith(w http.ResponseWriter, r *http.Request, encoded string, stream bool) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	ct := r.Header.Get("Content-Type")
	if !strings.HasPrefix(ct, "multipart/form-data") {
		http.Error(w, "expected multipart/form-data with meta and bundle parts", http.StatusBadRequest)
		return
	}

	tmp, err := os.CreateTemp("", "gitp2p-sync-*.bundle")
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	bundlePath := tmp.Name()
	defer os.Remove(bundlePath)

	opts := ApplyOptions{BundlePath: bundlePath, MaxBundleBytes: h.opts.MaxBundleBytes}
	var meta *SyncRequest

	reader, err := r.MultipartReader()
	if err != nil {
		http.Error(w, "invalid multipart body: "+err.Error(), http.StatusBadRequest)
		return
	}
	for {
		part, nextErr := reader.NextPart()
		if nextErr == io.EOF {
			break
		}
		if nextErr != nil {
			http.Error(w, "invalid multipart body: "+nextErr.Error(), http.StatusBadRequest)
			return
		}
		switch part.FormName() {
		case "meta":
			var req SyncRequest
			if decErr := json.NewDecoder(io.LimitReader(part, 8<<20)).Decode(&req); decErr != nil {
				http.Error(w, "invalid meta part: "+decErr.Error(), http.StatusBadRequest)
				return
			}
			meta = &req
		case "bundle":
			// One byte past the limit is enough to know the body is too large.
			n, copyErr := io.Copy(tmp, io.LimitReader(part, h.opts.MaxBundleBytes+1))
			if copyErr != nil {
				http.Error(w, copyErr.Error(), http.StatusInternalServerError)
				return
			}
			if n > h.opts.MaxBundleBytes {
				http.Error(w, fmt.Sprintf("bundle exceeds %d bytes", h.opts.MaxBundleBytes), http.StatusRequestEntityTooLarge)
				return
			}
		}
	}
	if err := tmp.Close(); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if meta == nil {
		http.Error(w, "missing meta part", http.StatusBadRequest)
		return
	}
	dir, err := h.resolveWorktreeAs(encoded, meta.User)
	if err != nil {
		writeResolveError(w, err)
		return
	}
	unlock, acquired := lockCheckout(dir)
	if !acquired {
		http.Error(w, "another sync is already running on this checkout", http.StatusConflict)
		return
	}
	defer unlock()

	// A previous nesting may have been interrupted: put its children back.
	if restored := RecoverNested(dir); len(restored) > 0 && h.opts.Warnf != nil {
		h.opts.Warnf("gitp2p: restored %d nested checkout(s) under %s from an interrupted nesting", len(restored), dir)
	}

	// Ownership check under the lock: the client checked too, but only here is
	// the answer authoritative (a concurrent sync may have recorded its claim in
	// between). Force never overrides someone else's claim.
	gitDir, gitDirErr := AbsGitDir(dir)
	if gitDirErr == nil && (meta.Source != "" || meta.OwnerID != "" || meta.Host != "") {
		if err := CheckOwner(gitDir, dir, Owner{Source: meta.Source, OwnerID: meta.OwnerID, Host: meta.Host, User: meta.User}); err != nil {
			writeMappingError(w, err)
			return
		}
	}

	opts.Dir = dir
	opts.User = meta.User
	opts.Source = meta.Source
	opts.OwnerID = meta.OwnerID
	opts.Host = meta.Host
	opts.Target = strings.TrimSpace(meta.Target)
	opts.Snapshot = strings.TrimSpace(meta.Snapshot)
	opts.Ignored = meta.Ignored
	opts.Force = meta.Force
	opts.ExpectedTree = strings.TrimSpace(meta.RemoteTree)
	opts.ExpectedDirty = meta.RemoteDirty
	opts.ExpectedPaths = meta.RemoteChangedPath
	if opts.Target == "" || opts.Snapshot == "" {
		http.Error(w, "target and snapshot are required", http.StatusBadRequest)
		return
	}

	var events *sseResponse
	if stream {
		events = newSSEResponse(w)
		if events == nil {
			http.Error(w, "streaming not supported", http.StatusInternalServerError)
			return
		}
		opts.OnStep = func(name string, fields map[string]any) { events.step(name, fields) }
	}

	res, err := ApplyBundle(opts)
	if err != nil {
		if events != nil {
			_, isConflict := err.(*ConflictError)
			events.fail(err.Error(), isConflict)
			return
		}
		code := http.StatusInternalServerError
		if _, isConflict := err.(*ConflictError); isConflict {
			code = http.StatusConflict
		}
		http.Error(w, err.Error(), code)
		return
	}
	if events != nil {
		events.done(res)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(res); err != nil {
		h.opts.Warnf("gitp2p: write sync response: %v", err)
	}
}

func writeResolveError(w http.ResponseWriter, err error) {
	code := http.StatusBadRequest
	switch err {
	case errOutsideRoots:
		code = http.StatusForbidden
	case errNotARepo:
		code = http.StatusNotFound
	}
	http.Error(w, err.Error(), code)
}

// resolveWorktreeAs decodes the path, expands a leading "~" against user's home
// and validates the result. Expansion happens before validation, because the
// raw path ("~/src/x") is not absolute yet.
func (h *handler) resolveWorktreeAs(encoded, user string) (string, error) {
	p, err := h.resolvePathAs(encoded, user)
	if err != nil {
		return "", err
	}
	if _, statErr := os.Stat(filepath.Join(p, ".git")); statErr != nil {
		return "", errNotARepo
	}
	return p, nil
}

// resolvePathAs decodes, expands "~" and validates the path without requiring a
// checkout to exist yet (syncing into an empty path initialises it).
func (h *handler) resolvePathAs(encoded, user string) (string, error) {
	raw, err := decodeEncodedPath(encoded)
	if err != nil {
		return "", err
	}
	expanded, err := ExpandUser(raw, user)
	if err != nil {
		return "", fmt.Errorf("%s", err)
	}
	return h.validatePath(expanded)
}

// EncodeRepo is the path segment that identifies a repository on the wire.
func EncodeRepo(repoPath string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(repoPath))
}

// endpointKind is which protocol step the request belongs to.
type endpointKind int

const (
	endpointUploadPack endpointKind = iota
	endpointInfoRefs
	endpointSync
	endpointSyncStream
	endpointFacts
	endpointInit
	endpointInitStream
	endpointClaim
)

// splitEndpoint returns the repository segment and which step was requested.
// git asks for "/info/refs" first and posts to "/git-upload-pack", so both
// spellings are accepted; only the segment right before the endpoint is
// decoded, which keeps the handler independent of the mount prefix.
func splitEndpoint(path string) (encoded string, kind endpointKind, ok bool) {
	segs := strings.Split(strings.Trim(path, "/"), "/")
	if len(segs) < 2 {
		return "", 0, false
	}
	if len(segs) >= 3 && segs[len(segs)-2] == "info" && segs[len(segs)-1] == "refs" {
		return segs[len(segs)-3], endpointInfoRefs, true
	}
	if len(segs) >= 3 && segs[len(segs)-1] == "stream" {
		switch segs[len(segs)-2] {
		case "sync":
			return segs[len(segs)-3], endpointSyncStream, true
		case "init":
			return segs[len(segs)-3], endpointInitStream, true
		}
	}
	switch segs[len(segs)-1] {
	case "git-upload-pack", "upload-pack":
		return segs[len(segs)-2], endpointUploadPack, true
	case "sync":
		return segs[len(segs)-2], endpointSync, true
	case "facts":
		return segs[len(segs)-2], endpointFacts, true
	case "init":
		return segs[len(segs)-2], endpointInit, true
	case "claim":
		return segs[len(segs)-2], endpointClaim, true
	default:
		return "", 0, false
	}
}

var (
	errOutsideRoots = fmt.Errorf("repository is outside the allowed roots")
	errNotARepo     = fmt.Errorf("not a git repository")
)

// resolveRepo validates the encoded path and returns the git directory.
func (h *handler) resolveRepo(encoded string) (string, error) {
	p, err := h.decodePath(encoded)
	if err != nil {
		return "", err
	}
	// upload-pack must be pointed at the git directory, which is either a
	// ".git" directory, a ".git" file (linked worktree: "gitdir: PATH"), or the
	// repository itself when it is bare.
	dotGit := filepath.Join(p, ".git")
	if fi, statErr := os.Stat(dotGit); statErr == nil {
		if fi.IsDir() {
			return dotGit, nil
		}
		if gitDir, readErr := readGitFile(dotGit, p); readErr == nil {
			return gitDir, nil
		}
	}
	if _, statErr := os.Stat(filepath.Join(p, "HEAD")); statErr == nil {
		return p, nil
	}
	return "", errNotARepo
}

// decodeEncodedPath turns the path segment back into the raw path.
func decodeEncodedPath(encoded string) (string, error) {
	if encoded == "" {
		return "", fmt.Errorf("missing repository in path")
	}
	raw, decErr := base64.RawURLEncoding.DecodeString(encoded)
	if decErr != nil {
		return "", fmt.Errorf("invalid repository encoding")
	}
	p := strings.TrimSpace(string(raw))
	if p == "" {
		return "", fmt.Errorf("missing repository in path")
	}
	return p, nil
}

// validatePath cleans an absolute path and checks it is inside an allowed root.
func (h *handler) validatePath(p string) (string, error) {
	if !filepath.IsAbs(p) {
		return "", fmt.Errorf("repository must be an absolute path")
	}
	p = filepath.Clean(p)
	if !h.allowed(p) {
		return "", errOutsideRoots
	}
	return p, nil
}

// decodePath decodes and validates in one step (git protocol endpoints).
func (h *handler) decodePath(encoded string) (string, error) {
	raw, err := decodeEncodedPath(encoded)
	if err != nil {
		return "", err
	}
	expanded, err := ExpandUser(raw, "")
	if err != nil {
		return "", fmt.Errorf("%s", err)
	}
	return h.validatePath(expanded)
}

// readGitFile resolves a ".git" file (how a linked worktree points at its git
// directory). Relative targets are resolved against the worktree.
func readGitFile(dotGit, worktree string) (string, error) {
	b, err := os.ReadFile(dotGit)
	if err != nil {
		return "", err
	}
	line := strings.TrimSpace(string(b))
	if !strings.HasPrefix(line, "gitdir:") {
		return "", fmt.Errorf("unsupported .git file")
	}
	target := strings.TrimSpace(strings.TrimPrefix(line, "gitdir:"))
	if target == "" {
		return "", fmt.Errorf("empty gitdir in .git file")
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(worktree, target)
	}
	target = filepath.Clean(target)
	if _, err := os.Stat(filepath.Join(target, "HEAD")); err != nil {
		return "", fmt.Errorf("gitdir %s has no HEAD", target)
	}
	return target, nil
}

func (h *handler) allowed(p string) bool {
	for _, root := range h.opts.Repos {
		root = filepath.Clean(strings.TrimSpace(root))
		if root == "" {
			continue
		}
		if p == root || strings.HasPrefix(p, root+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

// run streams one upload-pack invocation. The request body, when present, is
// fed to git's stdin; git's stdout goes straight to the response.
func (h *handler) run(w http.ResponseWriter, gitDir string, advertise bool, body io.Reader) {
	args := []string{
		// Both the worktree and its gitdir need an ownership exception: the
		// check matches the exact path handed to git.
		"-c", "safe.directory=" + filepath.Dir(gitDir),
		"-c", "safe.directory=" + gitDir,
		"-c", "uploadpack.allowAnySHA1InWant=true",
		"upload-pack", "--stateless-rpc",
	}
	if advertise {
		args = append(args, "--advertise-refs")
	}
	args = append(args, gitDir)

	cmd := exec.Command(h.opts.GitBin, args...)
	cmd.Stdout = w
	cmd.Stderr = os.Stderr
	if body != nil {
		cmd.Stdin = body
	}
	if err := cmd.Run(); err != nil {
		// Headers are already written; the client sees a truncated stream and
		// reports a protocol error.
		h.opts.Warnf("gitp2p: upload-pack %s: %v", gitDir, err)
	}
}
