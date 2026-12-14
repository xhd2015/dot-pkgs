//go:build unix

package proc

import (
	"errors"
	"os/exec"
	"syscall"
)

// SetProcessGroup puts cmd in its own process group so KillGroup can take the
// whole tree down. Without it, killing a shell that already forked its work
// (sh -c 'sleep 60') leaves the grandchild running and holding inherited
// pipes, which stalls handlers that wait for pipe EOF.
func SetProcessGroup(cmd *exec.Cmd) {
	if cmd == nil {
		return
	}
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setpgid = true
}

// KillGroup kills the process group led by pid with SIGKILL. An already gone
// process is not an error.
func KillGroup(pid int) error {
	if pid <= 0 {
		return nil
	}
	err := syscall.Kill(-pid, syscall.SIGKILL)
	if err != nil && !errors.Is(err, syscall.ESRCH) {
		return err
	}
	return nil
}
