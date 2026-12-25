//go:build !windows

package worktree

import (
	"os"
	"path/filepath"
	"syscall"
)

// lockExistingRepoMetadata takes an exclusive advisory lock on the existing
// HEAD file in the Git common directory. No lock file is created. The main
// HEAD is stable during worktree add/remove operations; the lock is only an
// arbitration primitive between dot-pkgs callers, not a Git lock protocol.
func lockExistingRepoMetadata(commonDir string) (func(), error) {
	head := filepath.Join(commonDir, "HEAD")
	file, err := os.Open(head)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX); err != nil {
		_ = file.Close()
		return nil, err
	}
	return func() {
		_ = syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
		_ = file.Close()
	}, nil
}
