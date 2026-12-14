//go:build unix

package proc

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestKillGroupReapsGrandchildren is the regression for "sh -c 'sleep 60'":
// killing only the shell leaves the grandchild alive and holding inherited
// pipes, which is what stalled request handlers waiting for EOF.
func TestKillGroupReapsGrandchildren(t *testing.T) {
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "child.pid")

	cmd := exec.Command("sh", "-c", "sleep 60 & echo $! > "+pidFile+"; wait")
	SetProcessGroup(cmd)
	if err := cmd.Start(); err != nil {
		t.Fatalf("start: %v", err)
	}
	shellPid := cmd.Process.Pid

	var grandchild int
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		b, err := os.ReadFile(pidFile)
		if err == nil && strings.TrimSpace(string(b)) != "" {
			grandchild, _ = strconv.Atoi(strings.TrimSpace(string(b)))
			if grandchild > 0 {
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	if grandchild <= 0 {
		_ = KillGroup(shellPid)
		_ = cmd.Wait()
		t.Fatal("grandchild pid was never written")
	}
	if err := syscall.Kill(grandchild, 0); err != nil {
		t.Fatalf("grandchild %d should be alive before the kill: %v", grandchild, err)
	}

	if err := KillGroup(shellPid); err != nil {
		t.Fatalf("KillGroup: %v", err)
	}
	_ = cmd.Wait()

	gone := false
	for i := 0; i < 100; i++ {
		if err := syscall.Kill(grandchild, 0); err != nil {
			gone = true
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !gone {
		t.Fatalf("grandchild %d survived KillGroup", grandchild)
	}

	// Killing an already dead group must not be an error.
	if err := KillGroup(shellPid); err != nil {
		t.Fatalf("KillGroup on a reaped group: %v", err)
	}
	if err := KillGroup(0); err != nil {
		t.Fatalf("KillGroup(0) must be a no-op: %v", err)
	}
}
