//go:build windows

package proc

import "os/exec"

// SetProcessGroup is a no-op on Windows (no process groups with this API).
func SetProcessGroup(cmd *exec.Cmd) {}

// KillGroup is a no-op on Windows; callers fall back to killing the child.
func KillGroup(pid int) error { return nil }
