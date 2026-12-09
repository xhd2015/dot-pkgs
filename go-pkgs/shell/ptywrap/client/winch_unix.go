//go:build !windows

package client

import (
	"os"
	"syscall"
)

// winchSignals are the signals a terminal resize arrives on.
func winchSignals() []os.Signal { return []os.Signal{syscall.SIGWINCH} }
