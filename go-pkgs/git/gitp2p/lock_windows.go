//go:build windows

package gitp2p

import "os"

// Windows has no flock; the registry is written by atomic rename either way, so
// the lock is best effort here.
func lockFile(f *os.File) error { return nil }

func unlockFile(f *os.File) error { return nil }
