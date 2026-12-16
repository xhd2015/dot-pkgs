//go:build !windows

package gitp2p

import (
	"os"
	"syscall"
)

// lockFile takes an exclusive advisory lock: syncs from several users may touch
// the registry at the same time.
func lockFile(f *os.File) error {
	return syscall.Flock(int(f.Fd()), syscall.LOCK_EX)
}

func unlockFile(f *os.File) error {
	return syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
}
