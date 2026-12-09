//go:build windows

package cloudflare

import (
	"errors"
	"os"
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

// setProcessGroup is a no-op on Windows: there are no POSIX process groups, and
// the caller stops the single child it started.
func setProcessGroup(cmd *exec.Cmd) {}

// killGroup stops the child. A negative pid is a POSIX group id here; Windows
// has no such id, so the same process is addressed once.
func killGroup(pid int, force bool) {
	if pid < 0 {
		pid = -pid
	}
	process, err := os.FindProcess(pid)
	if err != nil {
		return
	}
	_ = process.Kill()
}

// killWithSignal maps any signal onto termination: Windows has no signal
// delivery, and the callers only use this to stop a process.
func killWithSignal(pid int, sig syscall.Signal) error {
	if pid < 0 {
		pid = -pid
	}
	process, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	return process.Kill()
}

// stillActive is STILL_ACTIVE from processthreadsapi.h.
const stillActive = 259

// aliveLive probes whether pid names a live process. Access denied still means
// the process exists.
func aliveLive(pid int) bool {
	handle, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return errors.Is(err, windows.ERROR_ACCESS_DENIED)
	}
	defer windows.CloseHandle(handle)
	var code uint32
	if err := windows.GetExitCodeProcess(handle, &code); err != nil {
		return false
	}
	return code == stillActive
}
