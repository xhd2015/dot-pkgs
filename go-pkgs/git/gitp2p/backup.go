package gitp2p

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// Backup is a recovery point created before a forced sync overwrites the remote.
//
// It is a real git branch pointing at a commit whose tree is the remote's whole
// working tree at that moment, plus a worktree in the temp directory that
// materialises it. Nothing is copied by hand: the commit already carries the
// uncommitted content, so `git worktree add` is all that is needed.
type Backup struct {
	// Path is the worktree holding the pre-sync content.
	Path string `json:"path"`
	// Branch is gitp2p-backup-<ts>; its parent is the commit that was discarded.
	Branch string `json:"branch"`
	// Snapshot is the commit recording the working tree.
	Snapshot string `json:"snapshot"`
	// Head is the commit the checkout was on.
	Head string `json:"head"`
	// Paths is how many uncommitted paths the backup preserved.
	Paths int `json:"paths"`
}

// CreateBackup records the checkout's current state before a forced overwrite.
//
// Exclusions are ignored here on purpose: a backup must be complete, including
// build output the sync itself would never carry.
func CreateBackup(dir string) (Backup, error) {
	var b Backup
	// Everything, including build output the sync would normally skip: a forced
	// sync may delete exactly those files, so the backup must hold them.
	full := SnapshotOptions{Excludes: []string{}, IncludeIgnored: true}
	snap, err := TakeSnapshot(dir, full)
	if err != nil {
		return b, err
	}
	if snap.Tree == "" {
		return b, fmt.Errorf("gitp2p backup: empty snapshot for %s", dir)
	}

	ts := time.Now().Format("20060102-150405")
	branch := "gitp2p-backup-" + ts
	b.Path = filepath.Join(os.TempDir(), branch)
	b.Branch = branch
	b.Head = snap.Head
	b.Paths = snap.Dirty

	// Remove a stale worktree directory from an earlier run with the same name.
	if _, statErr := os.Stat(b.Path); statErr == nil {
		branch = fmt.Sprintf("%s-%d", branch, os.Getpid())
		b.Branch = branch
		b.Path = filepath.Join(os.TempDir(), branch)
	}

	snapCommit, err := gitOutput(dir, "commit-tree", snap.Tree, "-p", snap.Head, "-m", "gitp2p backup "+ts)
	if err != nil {
		return b, fmt.Errorf("gitp2p backup: record working tree: %w", err)
	}
	b.Snapshot = strings.TrimSpace(snapCommit)

	if _, err := gitOutput(dir, "worktree", "add", "-b", branch, b.Path, b.Snapshot); err != nil {
		return b, fmt.Errorf("gitp2p backup: create worktree %s: %w", b.Path, err)
	}
	// The server usually runs as root while the checkout belongs to a user;
	// hand the backup over so the owner can read it.
	chownTo(dir, b.Path)

	// Verify the materialised content before anything is destroyed.
	check, err := TakeSnapshot(b.Path, full)
	if err != nil {
		return b, fmt.Errorf("gitp2p backup: verify %s: %w", b.Path, err)
	}
	if check.Tree != snap.Tree {
		return b, fmt.Errorf("gitp2p backup: %s does not reproduce the working tree (%s != %s)", b.Path, check.Tree, snap.Tree)
	}
	return b, nil
}

// RecoveryLines are the commands a human needs to inspect or restore a backup.
func (b Backup) RecoveryLines() []string {
	return []string{
		"inspect : git -C " + b.Path + " status",
		"diff    : git diff " + b.Branch + "^ " + b.Branch,
		"commits : git log --oneline " + b.Branch + "^",
		"restore : git worktree add ~/restore-" + short(b.Snapshot) + " " + b.Snapshot,
		"cleanup : git worktree remove " + b.Path + " && git branch -D " + b.Branch,
	}
}

// chownTo makes path (and everything below it) owned by dir's owner, best
// effort: a failure only means the backup stays root-owned.
func chownTo(dir, path string) {
	fi, err := os.Stat(dir)
	if err != nil {
		return
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return
	}
	uid, gid := int(st.Uid), int(st.Gid)
	_ = filepath.WalkDir(path, func(p string, _ os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		_ = os.Chown(p, uid, gid)
		return nil
	})
}
