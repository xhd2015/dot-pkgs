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
// There are two kinds, by what had to be protected:
//
//   - commits only: Branch points at the commit the checkout was on. Nothing is
//     copied — the commits are already in the object store, and a branch is what
//     keeps them reachable (Path and Snapshot stay empty).
//   - uncommitted state: Snapshot is a commit whose tree is the working tree at
//     that moment and Branch's parent is Head; Path is a worktree registered for
//     it in the temp directory. The worktree is registered without checking
//     anything out: the commit already carries the content, and materialising
//     tens of thousands of files is exactly the cost a backup must not pay.
//     `checkout: git -C <path> checkout -f` brings the files back on demand.
type Backup struct {
	// Path is the worktree holding the pre-sync content (worktree backups only).
	Path string `json:"path,omitempty"`
	// Branch is gitp2p-backup-<ts>; its parent is the commit that was discarded.
	Branch string `json:"branch"`
	// Snapshot is the commit recording the working tree (worktree backups only).
	Snapshot string `json:"snapshot,omitempty"`
	// Head is the commit the checkout was on.
	Head string `json:"head"`
	// Paths is how many uncommitted paths the backup preserved.
	Paths int `json:"paths,omitempty"`
	// Commits is how many commits the branch keeps reachable.
	Commits int `json:"commits,omitempty"`
}

// CreateCommitBackup keeps the commits a forced sync is about to drop reachable:
// a branch at HEAD is the whole backup, and it costs nothing compared to the
// snapshot an earlier version took for every discard (a whole working tree,
// build output included, which is what made a diverged mirror take minutes).
func CreateCommitBackup(dir string, commits int) (Backup, error) {
	var b Backup
	head, err := gitOutput(dir, "rev-parse", "HEAD")
	if err != nil {
		return b, fmt.Errorf("gitp2p backup: read HEAD: %w", err)
	}
	b.Head = strings.TrimSpace(head)
	b.Branch = backupBranchName(dir)
	b.Commits = commits
	if out, err := gitOutput(dir, "branch", b.Branch, b.Head); err != nil {
		return b, fmt.Errorf("gitp2p backup: branch %s at %s: %v: %s", b.Branch, short(b.Head), err, strings.TrimSpace(out))
	}
	return b, nil
}

// backupBranchName picks the branch a backup gets, suffixing the pid when a
// backup already took this second's name.
func backupBranchName(dir string) string {
	base := "gitp2p-backup-" + time.Now().Format("20060102-150405")
	if _, err := gitOutput(dir, "rev-parse", "-q", "--verify", "refs/heads/"+base); err != nil {
		return base
	}
	return fmt.Sprintf("%s-%d", base, os.Getpid())
}

// CreateBackup records the checkout's uncommitted state before a forced
// overwrite: a commit carrying the working tree, and a worktree registered for
// it. excludes is the sync's effective ignore set — build output the sync would
// never carry stays out of the backup too, and hashing a node_modules tree is
// what made a forced sync of a diverged history take minutes.
func CreateBackup(dir string, excludes []string) (Backup, error) {
	var b Backup
	snap, err := TakeSnapshot(dir, SnapshotOptions{Excludes: excludes, IncludeIgnored: false})
	if err != nil {
		return b, err
	}
	if snap.Tree == "" {
		return b, fmt.Errorf("gitp2p backup: empty snapshot for %s", dir)
	}

	ts := time.Now().Format("20060102-150405")
	branch := backupBranchName(dir)
	b.Path = filepath.Join(os.TempDir(), branch)
	b.Branch = branch
	b.Head = snap.Head
	b.Paths = snap.Dirty

	snapCommit, err := gitOutput(dir, "commit-tree", snap.Tree, "-p", snap.Head, "-m", "gitp2p backup "+ts)
	if err != nil {
		return b, fmt.Errorf("gitp2p backup: record working tree: %w", err)
	}
	b.Snapshot = strings.TrimSpace(snapCommit)

	// --no-checkout: the commit already holds the content; writing the files out
	// is the expensive part of a backup on a large checkout and is only needed
	// when someone actually restores it (see RecoveryLines).
	if _, err := gitOutput(dir, "worktree", "add", "--no-checkout", "-b", branch, b.Path, b.Snapshot); err != nil {
		return b, fmt.Errorf("gitp2p backup: create worktree %s: %w", b.Path, err)
	}
	// The server usually runs as root while the checkout belongs to a user;
	// hand the backup over so the owner can read it.
	chownTo(dir, b.Path)
	return b, nil
}

// RecoveryLines are the commands a human needs to inspect or restore a backup.
func (b Backup) RecoveryLines() []string {
	if b.Path == "" {
		// Commits only: the branch is the backup.
		return []string{
			"inspect : git log --oneline " + b.Branch,
			"restore : git checkout " + b.Branch + "   (or: git reset --hard " + b.Branch + ")",
			"cleanup : git branch -D " + b.Branch,
		}
	}
	return []string{
		"checkout: git -C " + b.Path + " checkout -f",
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
