//go:build windows

package proc

import (
	"errors"

	"golang.org/x/sys/windows"
)

// stillActive is STILL_ACTIVE from processthreadsapi.h: GetExitCodeProcess
// reports it for a process that has not exited.
const stillActive = 259

// aliveLive probes whether pid names a live process. OpenProcess with
// PROCESS_QUERY_LIMITED_INFORMATION is the Windows equivalent of signal 0:
// access denied still means the process exists.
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
