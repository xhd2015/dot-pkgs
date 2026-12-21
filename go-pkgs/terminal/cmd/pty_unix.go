//go:build !windows

package cmd

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"syscall"
	"time"

	"github.com/creack/pty"
)

// errTerminalUnsupported is the answer every terminal entry point gives on
// Windows in this build: the Cmd tab runs a Unix pseudo-terminal, and there is
// no Windows implementation yet.
var errTerminalUnsupported = errors.New("the terminal is not available in this Windows build")

// runPty executes spec on a pseudo-terminal so tty-auto CLIs (git decorate,
// color) fire, then copies output to the sinks. Stdin is typed into the master
// while the run is alive, so a prompt can be answered; the line discipline does
// the echo and ^C.
func runPty(ctx context.Context, spec RunSpec) error {
	if len(spec.Argv) == 0 {
		return errors.New("cmd: Pty needs an argv")
	}
	cmd := exec.CommandContext(ctx, spec.Argv[0], spec.Argv[1:]...)
	cmd.Dir = spec.Dir
	cmd.Env = spec.Env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if err == nil || errors.Is(err, syscall.ESRCH) {
			return nil
		}
		return cmd.Process.Kill()
	}
	cmd.WaitDelay = time.Second
	ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: spec.Rows, Cols: spec.Cols})
	if err != nil {
		return err
	}
	defer func() { _ = ptmx.Close() }()
	if spec.OnOpen != nil {
		spec.OnOpen(ptyControl{ptmx: ptmx})
	}
	if spec.OnStart != nil && cmd.Process != nil {
		spec.OnStart(cmd.Process.Pid)
	}
	if spec.Stdin != nil {
		go func() {
			_, _ = io.Copy(ptmx, spec.Stdin)
		}()
	}
	copied := make(chan struct{})
	go func() {
		defer close(copied)
		dst := io.Writer(&ptyCRLF{sink: spec.Stdout})
		if spec.Raw != nil {
			dst = io.MultiWriter(spec.Raw, dst)
		}
		_, _ = io.Copy(dst, ptmx)
	}()
	waitErr := cmd.Wait()
	_ = ptmx.Close()
	<-copied
	return waitErr
}

type ptyControl struct{ ptmx *os.File }

func (c ptyControl) Resize(cols, rows uint16) error {
	if c.ptmx == nil || cols == 0 || rows == 0 {
		return errors.New("cmd: resize needs a positive size")
	}
	return pty.Setsize(c.ptmx, &pty.Winsize{Cols: cols, Rows: rows})
}

// ptyCRLF turns kernel ONLCR (`\r\n`) into `\n`. A lone `\r` stays: CLIs use
// it to rewrite the current line (spinners, percent bars).
type ptyCRLF struct{ sink io.Writer }

func (w *ptyCRLF) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	n := len(p)
	p = bytes.ReplaceAll(p, []byte{'\r', '\n'}, []byte{'\n'})
	_, err := w.sink.Write(p)
	return n, err
}
