// Package vite starts and supervises a Vite development server.
package vite

import (
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/xhd2015/dot-pkgs/go-pkgs/server/routeprefix"
)

const (
	defaultStartPort    = 5173
	defaultPortAttempts = 100
	readyAttempts       = 30
	readyInterval       = 500 * time.Millisecond
)

// Options controls one frontend dev server.
type Options struct {
	// Dir is the working directory for the dev server, relative to the caller
	// or absolute. It is required.
	Dir string
	// RoutePrefix is normalized and passed to Vite as --base when non-empty.
	RoutePrefix string
	// CheckPort reports whether a port is already occupied. Nil uses a
	// loopback TCP dial.
	CheckPort func(port int) bool
	// Stdout and Stderr receive messages and child-process output. Nil uses
	// os.Stdout and os.Stderr.
	Stdout io.Writer
	Stderr io.Writer
}

// EnsureFrontendDevServer starts `bun run dev` for the frontend in opts.Dir on
// an auto-selected free port (starting at 5173) and waits until the port is
// reachable. It returns the chosen port along with a channel that closes once
// the sub-process has fully terminated after ctx is cancelled.
//
// Selecting a free port dynamically means multiple projects can run in --dev
// mode in parallel; it also avoids accidentally proxying to another project's
// vite instance that happens to own 5173.
func EnsureFrontendDevServer(ctx context.Context, opts Options) (int, chan struct{}, error) {
	if strings.TrimSpace(opts.Dir) == "" {
		return 0, nil, fmt.Errorf("frontend dir is required")
	}
	stdout := opts.Stdout
	if stdout == nil {
		stdout = os.Stdout
	}
	stderr := opts.Stderr
	if stderr == nil {
		stderr = os.Stderr
	}
	checkPort := opts.CheckPort
	if checkPort == nil {
		checkPort = dialCheckPort
	}

	vitePort, err := findFreeVitePort(checkPort, defaultStartPort, defaultPortAttempts)
	if err != nil {
		return 0, nil, fmt.Errorf("pick frontend port: %v", err)
	}

	fmt.Fprintf(stdout, "Starting frontend dev server on port %d...\n", vitePort)
	args := devServerArgs(vitePort, opts.RoutePrefix)
	cmd := exec.Command("bun", args...)
	cmd.Dir = opts.Dir
	cmd.Stdout = stdout
	cmd.Stderr = stderr

	if err := cmd.Start(); err != nil {
		return 0, nil, fmt.Errorf("failed to start frontend dev server: %v", err)
	}

	// childExited closes once the sub-process is fully reaped.
	childExited := make(chan struct{})
	go func() {
		cmd.Wait()
		close(childExited)
	}()

	done := make(chan struct{})
	go func() {
		defer close(done)
		select {
		case <-ctx.Done():
			if cmd.Process != nil {
				fmt.Fprintln(stdout, "Stopping frontend dev server...")
				cmd.Process.Kill()
			}
			<-childExited
		case <-childExited:
		}
	}()

	fmt.Fprintf(stdout, "Waiting for frontend server on port %d...", vitePort)
	for i := 0; i < readyAttempts; i++ {
		// Exit the ready loop immediately if vite died (e.g. port in use) so
		// we surface the failure instead of hanging 30s.
		select {
		case <-childExited:
			fmt.Fprintln(stdout)
			return 0, nil, fmt.Errorf("frontend dev server exited before it became ready")
		default:
		}
		if checkPort(vitePort) {
			fmt.Fprintln(stdout, " Ready!")
			return vitePort, done, nil
		}
		time.Sleep(readyInterval)
		fmt.Fprint(stdout, ".")
	}
	fmt.Fprintln(stdout)
	return 0, nil, fmt.Errorf("frontend server failed to start within timeout")
}

func devServerArgs(port int, routePrefix string) []string {
	// `--` separates bun-run flags from the script's own flags so vite picks up
	// `--port`.
	args := []string{"run", "dev", "--", "--port", fmt.Sprintf("%d", port)}
	if base := routeprefix.NormalizeRoutePrefix(routePrefix); base != "" {
		args = append(args, "--base", strings.TrimRight(base, "/")+"/")
	}
	return args
}

func dialCheckPort(port int) bool {
	conn, err := net.DialTimeout("tcp", fmt.Sprintf("localhost:%d", port), time.Second)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

// findFreeVitePort returns the first port >= startPort that has nothing
// listening on localhost. It uses checkPort so the result reflects "can vite's
// default loopback listener use this port?" rather than a bind test on :port.
func findFreeVitePort(checkPort func(int) bool, startPort, maxAttempts int) (int, error) {
	for i := 0; i < maxAttempts; i++ {
		port := startPort + i
		if !checkPort(port) {
			return port, nil
		}
	}
	return 0, fmt.Errorf("no free port found in [%d, %d)", startPort, startPort+maxAttempts)
}
