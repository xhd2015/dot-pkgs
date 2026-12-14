package gitp2p

import (
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// HTTPOptions configures NewHTTPHandler.
type HTTPOptions struct {
	// Repos are the only path prefixes the handler will serve. Anything else
	// is refused with 403, so the handler can never become a general file
	// reader for the host.
	Repos []string
	// GitBin defaults to "git".
	GitBin string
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
//
// A client therefore uses `git fetch HOSTPREFIX/ENC SHA`.
func NewHTTPHandler(opts HTTPOptions) http.Handler {
	if opts.GitBin == "" {
		opts.GitBin = "git"
	}
	if opts.Warnf == nil {
		opts.Warnf = func(format string, args ...any) {
			fmt.Fprintf(os.Stderr, "warning: "+format+"\n", args...)
		}
	}
	return &handler{opts: opts}
}

type handler struct{ opts HTTPOptions }

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	encoded, isInfoRefs, ok := splitEndpoint(r.URL.Path)
	if !ok {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	gitDir, err := h.resolveRepo(encoded)
	if err != nil {
		code := http.StatusBadRequest
		switch err {
		case errOutsideRoots:
			code = http.StatusForbidden
		case errNotARepo:
			code = http.StatusNotFound
		}
		http.Error(w, err.Error(), code)
		return
	}

	if isInfoRefs {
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

// EncodeRepo is the path segment that identifies a repository on the wire.
func EncodeRepo(repoPath string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(repoPath))
}

// splitEndpoint returns the repository segment and whether this is the
// discovery request. git asks for "/info/refs" first and posts to
// "/git-upload-pack", so both spellings are accepted; only the segment right
// before the endpoint is decoded, which keeps the handler independent of the
// mount prefix.
func splitEndpoint(path string) (encoded string, isInfoRefs bool, ok bool) {
	segs := strings.Split(strings.Trim(path, "/"), "/")
	if len(segs) < 2 {
		return "", false, false
	}
	if len(segs) >= 3 && segs[len(segs)-2] == "info" && segs[len(segs)-1] == "refs" {
		return segs[len(segs)-3], true, true
	}
	switch segs[len(segs)-1] {
	case "git-upload-pack", "upload-pack":
		return segs[len(segs)-2], false, true
	default:
		return "", false, false
	}
}

var (
	errOutsideRoots = fmt.Errorf("repository is outside the allowed roots")
	errNotARepo     = fmt.Errorf("not a git repository")
)

// resolveRepo validates the encoded path and returns the git directory.
func (h *handler) resolveRepo(encoded string) (string, error) {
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
	if !filepath.IsAbs(p) {
		return "", fmt.Errorf("repository must be an absolute path")
	}
	p = filepath.Clean(p)
	if !h.allowed(p) {
		return "", errOutsideRoots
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
