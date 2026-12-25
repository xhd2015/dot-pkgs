//go:build windows

package worktree

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// lockExistingRepoMetadata locks the existing HEAD file with LockFileEx. No
// lock file is created, and the kernel releases the lock if the process exits.
func lockExistingRepoMetadata(commonDir string) (func(), error) {
	head := filepath.Join(commonDir, "HEAD")
	file, err := os.OpenFile(head, os.O_RDWR, 0)
	if err != nil {
		return nil, err
	}
	var overlapped windows.Overlapped
	if err := windows.LockFileEx(windows.Handle(file.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK, 0, 1, 0, &overlapped); err != nil {
		_ = file.Close()
		return nil, err
	}
	return func() {
		var overlapped windows.Overlapped
		_ = windows.UnlockFileEx(windows.Handle(file.Fd()), 0, 1, 0, &overlapped)
		_ = file.Close()
	}, nil
}
