// Package sweep classifies the uncommitted changes of a checkout into the ones
// that may be committed automatically and the ones that may not.
//
// It exists because two different questions must get the same answer:
//
//   - "is this tree dirty enough to block a fetch/ff update?" and
//   - "what may an automatic commit include?"
//
// Answering them with two predicates is how a repository ends up permanently
// unfetchable: a binary file that the committer refuses to stage is dirt that
// never goes away, so every later update skips with "dirty working tree". One
// classification, two consumers.
//
// The policy of what counts as scratch (a review-state directory, a cache) is
// the caller's: Options.ExcludePrefixes. This package only decides what git and
// the filesystem can answer on their own — text vs binary, file vs directory.
package sweep

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/xhd2015/dot-pkgs/go-pkgs/file/detect"
	"github.com/xhd2015/dot-pkgs/go-pkgs/git/cmd"
)

// Kind is what happened to a path, in the vocabulary a commit message uses.
type Kind string

const (
	KindModified Kind = "modified"
	KindAdded    Kind = "added"
	KindDeleted  Kind = "deleted"
	KindRenamed  Kind = "renamed"
)

// DefaultMaxFileBytes bounds how much of an unknown file is inspected. Binary
// detection reads a 512-byte header anyway; the bound keeps an unexpected
// multi-gigabyte file from being opened for every sweep.
const DefaultMaxFileBytes = 8 << 20

// Path is one entry of a plan.
type Path struct {
	// Path is repo-relative and slash-separated, as git reports it.
	Path string
	Kind Kind
	// IndexStatus and WorktreeStatus are the two porcelain columns ("M ", " D",
	// "D ", …). Callers need them because staging is status-dependent: `git add`
	// fails outright on a path whose deletion is already staged, while the same
	// path commits fine through a pathspec.
	IndexStatus    string
	WorktreeStatus string
	// Binary is set when the file's content is not text, so it must not be
	// committed by an automation that only ships knowledge.
	Binary bool
	// Reason explains an exclusion in the operator's words. Empty for inclusions.
	Reason string
}

// Plan is the classification of a working tree. Include and Exclude partition
// the same paths: nothing appears in both, and every dirty path appears once.
type Plan struct {
	Include []Path
	Exclude []Path
}

// IncludePaths returns the repo-relative paths to stage, sorted.
func (p *Plan) IncludePaths() []string {
	if p == nil || len(p.Include) == 0 {
		return nil
	}
	out := make([]string, 0, len(p.Include))
	for _, e := range p.Include {
		out = append(out, e.Path)
	}
	sort.Strings(out)
	return out
}

// StagedDeleted reports whether this path's removal is already in the index.
//
// Such a path must not be passed to `git add`: git answers "pathspec … did not
// match any files" and exits 128 for the whole command, so one staged deletion
// would block every automatic commit. It is already staged, and a commit pathspec
// still records it.
func (p Path) StagedDeleted() bool {
	return strings.ContainsRune(p.IndexStatus, 'D')
}

// Dirty reports whether anything must be committed. An excluded-only tree is
// deliberately not dirty: that is the whole point of the classification, and the
// callers use it to decide whether a fetch/ff update may proceed.
func (p *Plan) Dirty() bool { return p != nil && len(p.Include) > 0 }

// ExcludedCounts summarizes exclusions for one log line, e.g.
// "1 binary, 2 scratch". Empty when nothing was excluded.
func (p *Plan) ExcludedCounts() string {
	if p == nil || len(p.Exclude) == 0 {
		return ""
	}
	binary, scratch := 0, 0
	for _, e := range p.Exclude {
		if e.Binary {
			binary++
			continue
		}
		scratch++
	}
	var parts []string
	if binary > 0 {
		parts = append(parts, plural(binary, "binary file", "binary files"))
	}
	if scratch > 0 {
		parts = append(parts, plural(scratch, "scratch path", "scratch paths"))
	}
	return strings.Join(parts, ", ")
}

func plural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %s", n, many)
}

// Options configures BuildPlan.
type Options struct {
	// Dir is any directory inside the checkout; git resolves the root.
	Dir string
	// ExcludePrefixes are repo-relative path prefixes the caller refuses to
	// commit automatically (e.g. "ai-workshop/review-state/"). A rename is
	// checked on both ends: moving a file out of an excluded directory is a real
	// change, and moving one into it must not hide the source.
	ExcludePrefixes []string
	// MaxFileBytes overrides DefaultMaxFileBytes (0 → default). Negative means
	// "never inspect content": every unknown-added path is then treated as
	// binary, which is the safe answer when the caller cannot afford the read.
	MaxFileBytes int64
}

// BuildPlan classifies the checkout's uncommitted paths.
//
// It always asks git for --untracked-files=all: the default mode collapses a new
// directory into one "dir/" entry, and a directory has no content to sniff, so a
// __pycache__ of .pyc files would look like an ordinary path and be committed.
func BuildPlan(ctx context.Context, opts Options) (*Plan, error) {
	dir := strings.TrimSpace(opts.Dir)
	if dir == "" {
		return nil, fmt.Errorf("sweep: Options.Dir is required")
	}
	raw, err := cmd.Run(ctx, dir, "status", "--porcelain=v1", "-z", "--untracked-files=all")
	if err != nil {
		return nil, err
	}
	return BuildPlanFromPorcelain(dir, raw, opts)
}

// BuildPlanFromPorcelain classifies `git status --porcelain=v1 -z
// --untracked-files=all` output the caller already obtained.
//
// It exists so a caller that must run git through its own abstraction (an
// injectable runner, a remote shell) still gets exactly the same classification as
// BuildPlan. The flag combination is part of the contract: without -uall a new
// directory arrives as one entry and its contents are never inspected.
func BuildPlanFromPorcelain(dir, raw string, opts Options) (*Plan, error) {
	if strings.TrimSpace(dir) == "" {
		return nil, fmt.Errorf("sweep: dir is required")
	}
	maxBytes := opts.MaxFileBytes
	if maxBytes == 0 {
		maxBytes = DefaultMaxFileBytes
	}
	plan := &Plan{}
	for _, e := range ParsePorcelain(raw) {
		plan.add(Options{Dir: dir, ExcludePrefixes: opts.ExcludePrefixes}, e, maxBytes)
	}
	sortPaths(plan.Include)
	sortPaths(plan.Exclude)
	return plan, nil
}

func sortPaths(paths []Path) {
	sort.Slice(paths, func(i, j int) bool { return paths[i].Path < paths[j].Path })
}

// Entry is one dirty path as git reported it, before any policy is applied.
type Entry struct {
	// Path is the target path (the new name, for a rename).
	Path string
	// OrigPath is the rename source, empty otherwise.
	OrigPath string
	// Status is the two-column porcelain code, e.g. " M", "??", "R ".
	Status string
}

// ParsePorcelain parses `git status --porcelain=v1 -z` output.
//
// In -z form a rename or copy is followed by its source path as a second
// NUL-terminated field, and paths are never quoted. Parsing is exported because
// the dirty predicate and the committer share it and must never disagree about
// how a line is read.
func ParsePorcelain(raw string) []Entry {
	if raw == "" {
		return nil
	}
	fields := strings.Split(raw, "\x00")
	entries := make([]Entry, 0, len(fields))
	for i := 0; i < len(fields); i++ {
		field := fields[i]
		if len(field) < 4 {
			continue
		}
		e := Entry{Status: field[:2], Path: field[3:]}
		if strings.ContainsAny(e.Status[:1], "RC") {
			// The source path is the next NUL-terminated field.
			if i+1 < len(fields) {
				i++
				e.OrigPath = fields[i]
			}
		}
		entries = append(entries, e)
	}
	return entries
}

func (p *Plan) add(opts Options, e Entry, maxBytes int64) {
	kind := kindOf(e)
	if kind == "" {
		return
	}
	// A trailing slash is how git reports an untracked nested repository: there is
	// no file content to check and committing it would advance a gitlink to a
	// commit that may not exist anywhere else.
	if strings.HasSuffix(e.Path, "/") || (e.OrigPath != "" && strings.HasSuffix(e.OrigPath, "/")) {
		p.Exclude = append(p.Exclude, Path{Path: strings.TrimSuffix(e.Path, "/"), Kind: kind,
			Reason: "directory or nested repository"})
		return
	}
	if prefix, ok := matchPrefix(e.Path, opts.ExcludePrefixes); ok {
		p.Exclude = append(p.Exclude, Path{Path: e.Path, Kind: kind, Reason: "excluded by policy (" + prefix + ")"})
		return
	}
	if e.OrigPath != "" {
		if prefix, ok := matchPrefix(e.OrigPath, opts.ExcludePrefixes); ok {
			// A rename out of an excluded directory is a real change; keeping only
			// the target would silently drop the removal from the source.
			p.Exclude = append(p.Exclude, Path{Path: e.Path, Kind: kind,
				Reason: "rename from excluded policy (" + prefix + ")"})
			return
		}
	}
	bin, reason := isBinaryPath(opts.Dir, e, kind, maxBytes)
	if bin {
		p.Exclude = append(p.Exclude, Path{Path: e.Path, Kind: kind, Binary: true, Reason: reason})
		return
	}
	p.Include = append(p.Include, Path{Path: e.Path, Kind: kind,
		IndexStatus: e.Status[:1], WorktreeStatus: e.Status[1:]})
}

func kindOf(e Entry) Kind {
	code := e.Status
	switch {
	case strings.ContainsAny(code, "RC"):
		return KindRenamed
	case code == "??":
		return KindAdded
	case strings.ContainsRune(code, 'A'):
		return KindAdded
	case strings.ContainsRune(code, 'D'):
		return KindDeleted
	case strings.ContainsAny(code, "MTU"):
		return KindModified
	}
	return ""
}

func matchPrefix(path string, prefixes []string) (string, bool) {
	for _, prefix := range prefixes {
		prefix = strings.TrimSpace(prefix)
		if prefix == "" {
			continue
		}
		if strings.HasPrefix(path, prefix) {
			return prefix, true
		}
	}
	return "", false
}

// isBinaryPath decides whether the path's content forbids committing it.
//
// A deletion has no content left, so it is never binary: refusing to commit the
// removal would leave the file tracked forever.
func isBinaryPath(dir string, e Entry, kind Kind, maxBytes int64) (bool, string) {
	if kind == KindDeleted {
		return false, ""
	}
	if maxBytes < 0 {
		return true, "content not inspected (no read budget)"
	}
	full := filepath.Join(dir, filepath.FromSlash(e.Path))
	info, err := os.Stat(full)
	if err != nil {
		// git reported a path that cannot be read: vanished between status and
		// inspection, or a checkout this process cannot see. Not binary — claiming
		// so would silently declare the tree clean while the change is still there.
		return false, ""
	}
	if info.IsDir() {
		return true, "directory or nested repository"
	}
	if info.Size() > maxBytes {
		return true, fmt.Sprintf("larger than %d bytes", maxBytes)
	}
	desc, binary, derr := detect.DetectFileType(full)
	if derr != nil {
		// Same reasoning: an unreadable file is unknown, and "unknown" must stay
		// visible to the caller rather than be filed under "ignorable".
		return false, ""
	}
	if binary {
		if strings.TrimSpace(desc) == "" {
			desc = "binary"
		}
		return true, desc
	}
	return false, ""
}
