package gitp2p

import (
	"fmt"
	"sort"
	"strings"
)

// IgnoreMode decides whose ignore rules define what is in the file plan.
type IgnoreMode string

const (
	// IgnoreUnion excludes a path when either side ignores it. This is the
	// default: it keeps both sides' snapshots comparable even when their
	// .gitignore files differ.
	IgnoreUnion IgnoreMode = "union"
	// IgnoreLocal applies only this machine's ignore rules; the remote's rules
	// have no say, so a file the remote ignores is an ordinary untracked file.
	IgnoreLocal IgnoreMode = "local"
)

// Ignored lists the untracked paths this checkout ignores. A directory that is
// ignored as a whole is reported as a single entry ("node_modules/"), so the
// list stays small enough to travel with a request.
func Ignored(dir string) ([]string, error) {
	out, err := gitOutput(dir, "ls-files", "-z", "--others", "--ignored", "--exclude-standard", "--directory")
	if err != nil {
		return nil, fmt.Errorf("gitp2p: list ignored: %w", err)
	}
	var paths []string
	for _, p := range strings.Split(out, "\x00") {
		if p != "" {
			paths = append(paths, p)
		}
	}
	// A nested checkout inside this one is another worktree, not content of this
	// repository: exclude it even when this repository does not gitignore it, or
	// its files would travel with the parent's snapshot. Tracked gitlinks (a
	// submodule) are real content and stay.
	paths = append(paths, untrackedNestedCheckouts(dir)...)
	sort.Strings(paths)
	return paths, nil
}

// EffectiveIgnored merges the ignore rules that take part in a sync with the
// explicit excludes (the default list plus any --exclude the user passed).
//
//	IgnoreUnion: anything either side ignores is out of the plan.
//	IgnoreLocal: only the client's (local) rules count; remote is ignored.
func EffectiveIgnored(mode IgnoreMode, local, remote, explicit []string) []string {
	sets := [][]string{local, explicit}
	if mode != IgnoreLocal {
		sets = append(sets, remote)
	}
	seen := map[string]struct{}{}
	var out []string
	for _, set := range sets {
		for _, p := range set {
			p = strings.TrimSpace(p)
			if p == "" {
				continue
			}
			if _, ok := seen[p]; ok {
				continue
			}
			seen[p] = struct{}{}
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out
}

// matchesE reports whether path is covered by one of the exclusion entries: an
// entry is either a path or a directory prefix (written with a trailing slash).
func matchesE(path string, entries []string) bool {
	for _, e := range entries {
		e = strings.TrimSpace(e)
		if e == "" {
			continue
		}
		if strings.HasSuffix(e, "/") {
			// "node_modules/" also excludes a staged gitlink named exactly
			// "node_modules" (a nested repository is one index entry, no slash).
			if strings.HasPrefix(path, e) || path == strings.TrimSuffix(e, "/") {
				return true
			}
			continue
		}
		if path == e || strings.HasPrefix(path, e+"/") {
			return true
		}
	}
	return false
}

// normalizeExcludes trims the entries and drops the ones that cannot be used
// as a path or prefix.
func normalizeExcludes(entries []string) []string {
	var out []string
	for _, e := range entries {
		e = strings.TrimSpace(e)
		if e == "" || strings.ContainsAny(e, "'\"\\ \t") {
			continue
		}
		out = append(out, e)
	}
	return out
}

// filterIn returns the paths covered by an exclusion entry.
func filterIn(paths, entries []string) []string {
	var out []string
	for _, p := range paths {
		if matchesE(p, entries) {
			out = append(out, p)
		}
	}
	return out
}

// filterNotIn returns the paths that no exclusion entry covers.
func filterNotIn(paths, entries []string) []string {
	var out []string
	for _, p := range paths {
		if !matchesE(p, entries) {
			out = append(out, p)
		}
	}
	return out
}
