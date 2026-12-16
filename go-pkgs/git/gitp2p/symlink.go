package gitp2p

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// relativizeSymlinks rewrites the symlinks of a staged tree so their targets are
// relative paths.
//
// A checkout keeps symlinks as entries with mode 120000 whose blob is the target
// path: git syncs them exactly like files, and checkout creates them. What does
// not travel is an absolute target — /Users/me/... is meaningless on another
// machine. The same relative path works on both sides, so an absolute target is
// rewritten to be relative to the link's own directory. Relative targets, and
// symlinks that point nowhere in particular, are left alone.
//
// The rewrite is done in the index (hash-object + update-index --cacheinfo) and
// the tree is written again, which is far cheaper than re-staging the worktree.
func relativizeSymlinks(dir string, env map[string]string, tree string) (string, error) {
	entries, err := symlinkEntries(dir, tree)
	if err != nil {
		return tree, err
	}
	if len(entries) == 0 {
		return tree, nil
	}
	changed := false
	for _, entry := range entries {
		target, err := gitOutputEnv(dir, env, "cat-file", "-p", entry.blob)
		if err != nil {
			return tree, fmt.Errorf("gitp2p: read symlink %s: %w", entry.path, err)
		}
		// The blob is the target verbatim: git stores no trailing newline.
		target = strings.TrimSuffix(target, "\n")
		if !filepath.IsAbs(target) {
			continue
		}
		// Both sides must be absolute for Rel: the link's directory is a
		// repository-relative path, the target is not.
		linkDir := filepath.Join(dir, filepath.FromSlash(filepath.Dir(entry.path)))
		relative, err := filepath.Rel(linkDir, filepath.FromSlash(target))
		if err != nil {
			continue // different volumes on Windows: leave the target as it is
		}
		blob, err := hashObject(dir, env, filepath.ToSlash(relative))
		if err != nil {
			return tree, err
		}
		if _, err := gitOutputEnv(dir, env, "update-index", "--cacheinfo", "120000,"+blob+","+entry.path); err != nil {
			return tree, fmt.Errorf("gitp2p: rewrite symlink %s: %w", entry.path, err)
		}
		changed = true
	}
	if !changed {
		return tree, nil
	}
	updated, err := gitOutputEnv(dir, env, "write-tree")
	if err != nil {
		return tree, fmt.Errorf("gitp2p: write-tree after symlinks: %w", err)
	}
	return strings.TrimSpace(updated), nil
}

// symlinkEntry is one mode-120000 entry of a tree.
type symlinkEntry struct {
	path string
	blob string
}

// symlinkEntries lists the symlinks in a tree, in one git call.
func symlinkEntries(dir, tree string) ([]symlinkEntry, error) {
	out, err := gitOutput(dir, "ls-tree", "-r", "-z", tree)
	if err != nil {
		return nil, fmt.Errorf("gitp2p: list symlinks in %s: %w", tree, err)
	}
	var entries []symlinkEntry
	for _, record := range strings.Split(out, "\x00") {
		if record == "" {
			continue
		}
		// "<mode> <type> <object>\t<path>"
		meta, path, ok := strings.Cut(record, "\t")
		if !ok {
			continue
		}
		fields := strings.Fields(meta)
		if len(fields) < 3 || fields[0] != "120000" {
			continue
		}
		entries = append(entries, symlinkEntry{path: path, blob: fields[2]})
	}
	return entries, nil
}

// hashObject stores one blob and answers its id, so an index entry can point at
// it without touching the worktree.
func hashObject(dir string, env map[string]string, content string) (string, error) {
	out, err := gitInputEnv(dir, env, content, "hash-object", "-w", "--stdin")
	if err != nil {
		return "", fmt.Errorf("gitp2p: hash-object: %w", err)
	}
	return strings.TrimSpace(out), nil
}

// lstatIsSymlink reports whether path is a symlink (a broken one included).
func lstatIsSymlink(path string) bool {
	fi, err := os.Lstat(path)
	return err == nil && fi.Mode()&os.ModeSymlink != 0
}
