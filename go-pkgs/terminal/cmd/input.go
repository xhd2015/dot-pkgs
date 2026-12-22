package cmd

import (
	"context"
	"errors"
	"io"
	"sync"

	cmdtypes "github.com/xhd2015/dot-pkgs/go-pkgs/terminal/cmd/types"
)

// errCmdInputClosed answers a write to a run that is no longer accepting input:
// its process ended, or it had no terminal to type into.
var errCmdInputClosed = errors.New("run is not accepting input")

// cmdPtyInput is the input side of one Cmd run's terminal.
//
// HTTP requests queue bytes and the pty copy goroutine drains them, so a
// request handler never blocks on a process that is not reading its terminal.
type cmdPtyInput struct {
	mu      sync.Mutex
	pending []byte
	chunks  chan []byte
	done    chan struct{}
	once    sync.Once
}

func newCmdPtyInput() *cmdPtyInput {
	return &cmdPtyInput{chunks: make(chan []byte, 16), done: make(chan struct{})}
}

// Read satisfies io.Reader for the runner's Stdin.
func (in *cmdPtyInput) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	for {
		in.mu.Lock()
		if len(in.pending) > 0 {
			n := copy(p, in.pending)
			in.pending = in.pending[n:]
			in.mu.Unlock()
			return n, nil
		}
		in.mu.Unlock()
		select {
		case chunk := <-in.chunks:
			in.mu.Lock()
			in.pending = chunk
			in.mu.Unlock()
		case <-in.done:
			// Drain bytes queued before Close so input sent just before Stop
			// is not lost.
			select {
			case chunk := <-in.chunks:
				in.mu.Lock()
				in.pending = chunk
				in.mu.Unlock()
			default:
				return 0, io.EOF
			}
		}
	}
}

// Write queues bytes for the terminal. It returns errCmdInputClosed once the
// run has ended, or ctx.Err() if the terminal stays unavailable too long.
func (in *cmdPtyInput) Write(ctx context.Context, data []byte) error {
	select {
	case <-in.done:
		return errCmdInputClosed
	default:
	}
	chunk := append([]byte(nil), data...)
	select {
	case in.chunks <- chunk:
		return nil
	case <-in.done:
		return errCmdInputClosed
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Close ends the run's terminal input. Safe to call more than once.
func (in *cmdPtyInput) Close() {
	in.once.Do(func() { close(in.done) })
}

func (r *cmdRun) writeInput(ctx context.Context, data []byte) error {
	r.mu.Lock()
	input := r.input
	host := r.host
	running := r.meta.Status == cmdtypes.RunStatusRunning
	r.mu.Unlock()
	if !running {
		return errCmdInputClosed
	}
	if host != nil {
		// The pty lives in the host: the bytes go over its socket.
		return host.Input(data)
	}
	if input == nil {
		return errCmdInputClosed
	}
	return input.Write(ctx, data)
}

func (r *cmdRun) clearInput() {
	r.mu.Lock()
	input := r.input
	r.input = nil
	r.mu.Unlock()
	if input != nil {
		input.Close()
	}
}
