//go:build !windows

package cloudflare

import (
	"os/exec"
	"syscall"
)

// setProcessGroup puts cloudflared in its own process group, so a stop reaches
// the tunnel and everything it spawned.
func setProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

// killGroup signals the process group, then the leader itself in case the group
// was already detached.
func killGroup(pid int, force bool) {
	sig := syscall.SIGTERM
	if force {
		sig = syscall.SIGKILL
	}
	_ = syscall.Kill(-pid, sig)
	_ = syscall.Kill(pid, sig)
}

// killWithSignal delivers one signal to one pid.
func killWithSignal(pid int, sig syscall.Signal) error {
	return syscall.Kill(pid, sig)
}

// aliveLive reports whether pid names a live process, without signalling it.
func aliveLive(pid int) bool {
	return syscall.Kill(pid, 0) == nil
}
