//go:build !windows

package proc

import "syscall"

// aliveLive probes existence / permission without delivering a real signal.
func aliveLive(pid int) bool {
	return syscall.Kill(pid, 0) == nil
}
