//go:build windows

package idalloc

import (
	"os"

	"golang.org/x/sys/windows"
)

// lockExclusive blocks until this process holds the allocator's lock file.
// Windows has no flock: LockFileEx on the same byte range is the equivalent
// kernel arbiter, and a blocking LockFileEx waits without polling.
func lockExclusive(file *os.File) error {
	var overlapped windows.Overlapped
	return windows.LockFileEx(windows.Handle(file.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK, 0, 1, 0, &overlapped)
}

func unlock(file *os.File) {
	var overlapped windows.Overlapped
	_ = windows.UnlockFileEx(windows.Handle(file.Fd()), 0, 1, 0, &overlapped)
}
