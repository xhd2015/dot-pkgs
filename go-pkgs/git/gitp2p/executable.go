package gitp2p

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/xhd2015/dot-pkgs/go-pkgs/file/detect"
)

// isExecutable reports whether dir/rel is an executable binary (ELF, Mach-O or
// PE). Images, archives and databases are not: they are content someone means to
// keep, while an executable is something each machine builds for itself.
//
// A symlink is never one: the detector opens the file, and following the link
// would drop a link that merely points at a binary. The link is a cheap entry to
// mirror, not a build output.
func isExecutable(dir, rel string) bool {
	path := filepath.Join(dir, filepath.FromSlash(rel))
	if fi, err := os.Lstat(path); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		return false
	}
	ok, _, err := detect.IsExecutableBinary(path)
	return err == nil && ok
}

// dropExecutables takes executable binaries out of the staged tree: an
// executable is built on each machine, so its bytes never need to travel — not
// with a plain sync and not with a forced one either.
//
// A path that has no entry in rev (an untracked build) is removed from the
// index, so it simply is not in the tree. A path that rev does track keeps rev's
// entry, so the tree carries the committed content instead of the rebuilt
// binary. Deletions are left alone: removing a file costs no bytes, and not
// syncing it would keep the two sides different forever.
//
// It returns the paths it kept out, for reporting.
func dropExecutables(dir string, env map[string]string, rev, tree string) ([]string, error) {
	changes, err := changedEntries(dir, rev, tree)
	if err != nil {
		return nil, err
	}
	if len(changes) == 0 {
		return nil, nil
	}
	var drop []string
	var restore []string
	for _, p := range changes {
		if !isExecutable(dir, p) {
			continue
		}
		drop = append(drop, p)
		restore = append(restore, p)
	}
	if len(drop) == 0 {
		return nil, nil
	}
	// Paths rev tracks go back to rev's entry; the rest leave the index, which is
	// what takes them out of the tree.
	tracked, err := trackedEntries(dir, rev, restore)
	if err != nil {
		return nil, err
	}
	var untracked []string
	for _, p := range drop {
		if entry, ok := tracked[p]; ok {
			if err := restoreEntry(dir, env, p, entry); err != nil {
				return nil, err
			}
			continue
		}
		untracked = append(untracked, p)
	}
	if len(untracked) > 0 {
		input := strings.Join(untracked, "\x00") + "\x00"
		if _, err := gitInputEnv(dir, env, input, "update-index", "-z", "--force-remove", "--stdin"); err != nil {
			return nil, fmt.Errorf("gitp2p: drop executable paths: %w", err)
		}
	}
	return drop, nil
}

// changedEntries lists the paths whose staged content differs from rev: the
// additions and modifications a snapshot is about to carry.
func changedEntries(dir, rev, tree string) ([]string, error) {
	out, err := gitOutput(dir, "diff-tree", "-r", "--no-renames", "--raw", "-z", rev, tree)
	if err != nil {
		return nil, fmt.Errorf("gitp2p: diff-tree: %w", err)
	}
	fields := strings.Split(out, "\x00")
	var paths []string
	for i := 0; i+1 < len(fields); i += 2 {
		meta := strings.TrimPrefix(strings.TrimSpace(fields[i]), ":")
		path := fields[i+1]
		if meta == "" || path == "" {
			continue
		}
		parts := strings.Fields(meta)
		if len(parts) < 5 {
			continue
		}
		switch parts[4] {
		case "M", "A":
			paths = append(paths, path)
		}
	}
	return paths, nil
}

// trackedEntry is one object the tree of rev carries for a path.
type trackedEntry struct {
	mode string
	sha  string
}

// trackedEntries looks up the given paths in rev's tree.
func trackedEntries(dir, rev string, paths []string) (map[string]trackedEntry, error) {
	out := map[string]trackedEntry{}
	if len(paths) == 0 {
		return out, nil
	}
	args := append([]string{"ls-tree", "-z", rev, "--"}, paths...)
	raw, err := gitOutput(dir, args...)
	if err != nil {
		return nil, fmt.Errorf("gitp2p: ls-tree %s: %w", rev, err)
	}
	for _, rec := range strings.Split(raw, "\x00") {
		if rec == "" {
			continue
		}
		meta, path, ok := strings.Cut(rec, "\t")
		if !ok {
			continue
		}
		parts := strings.Fields(meta)
		if len(parts) != 3 {
			continue
		}
		out[path] = trackedEntry{mode: parts[0], sha: parts[2]}
	}
	return out, nil
}

// restoreEntry points the staged path at the object rev carries.
func restoreEntry(dir string, env map[string]string, path string, e trackedEntry) error {
	if _, err := gitOutputEnv(dir, env, "update-index", "--cacheinfo", e.mode+","+e.sha+","+path); err != nil {
		return fmt.Errorf("gitp2p: keep committed %s: %w", path, err)
	}
	return nil
}
