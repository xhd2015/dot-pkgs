package cmd

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/xhd2015/dot-pkgs/go-pkgs/terminal/cmd/models"
	cmdtypes "github.com/xhd2015/dot-pkgs/go-pkgs/terminal/cmd/types"
)

// A run's lifetime says how long its process may live. Attached is the default:
// the pty belongs to the server that started it and the process dies with it.
// Detached hands the pty to a host process of its own, so the command keeps
// running after the server exits and the next server adopts it.
const (
	LifetimeAttached = "attached"
	LifetimeDetached = "detached"
)

func normalizeLifetime(value string) (string, error) {
	switch value {
	case "", LifetimeAttached:
		return LifetimeAttached, nil
	case LifetimeDetached:
		return LifetimeDetached, nil
	}
	return "", badRequest("lifetime must be attached or detached")
}

// Names the host exchange uses. host.json and exit.json sit next to meta.json
// in the run directory: host.json proves which process owns the pty, exit.json
// is the one record of how the command ended when no server was watching.
const (
	hostInfoFile   = "host.json"
	hostExitFile   = "exit.json"
	hostSocketFile = "ctl.sock"

	hostOpStatus  = "status"
	hostOpStop    = "stop"
	hostOpInput   = "input"
	hostOpResize  = "resize"
	hostOpWatch   = "watch"
	hostOpOut     = "out"
	hostOpExit    = "exit"
	hostOpOK      = "ok"
	hostOpFailure = "error"
)

// HostInfo is written by the host as soon as its child exists: the next server
// reads it to tell this run's host from a process that reused its pid.
type HostInfo struct {
	// Addr is how the engine reaches this host: "unix:<path>" in a host
	// process, "tcp:<host:port>" when a test runs the host in this process.
	Addr      string `json:"addr,omitempty"`
	HostPID   int    `json:"hostPid"`
	ChildPID  int    `json:"childPid"`
	StartedAt string `json:"startedAt"`
	Command   string `json:"command,omitempty"`
	Cwd       string `json:"cwd,omitempty"`
}

// HostExit is one run's ending, written by the host when its child is gone.
type HostExit struct {
	Status    string `json:"status"`
	ExitCode  int    `json:"exitCode"`
	EndedAt   string `json:"endedAt"`
	Truncated bool   `json:"truncated,omitempty"`
}

// hostRequest is one line the engine sends over the host socket.
type hostRequest struct {
	Op   string `json:"op"`
	Data string `json:"data,omitempty"`
	Cols int    `json:"cols,omitempty"`
	Rows int    `json:"rows,omitempty"`
}

// hostFrame is one line the host sends back: an answer, a chunk of raw pty
// output, or the final exit record.
type hostFrame struct {
	Op    string    `json:"op"`
	Error string    `json:"error,omitempty"`
	Info  *HostInfo `json:"info,omitempty"`
	Exit  *HostExit `json:"exit,omitempty"`
	Data  string    `json:"data,omitempty"`
}

// hostRunFunc runs one command on a pty: the real host process uses runPty,
// an in-process host (tests) hands in the declared-world answer instead.
type hostRunFunc func(ctx context.Context, spec RunSpec) error

// hostServer owns one run's pty, its out.log and the socket the engine talks
// to. The same value serves the real host process (RunHost) and the in-process
// host a test starts (RunHostInProcess).
type hostServer struct {
	dir       string
	meta      models.RunMeta
	run       hostRunFunc
	inProcess bool
	addr      string

	file *os.File
	log  *cmdLogWriter

	mu        sync.Mutex
	control   PtyControl
	cols      int
	rows      int
	history   []byte
	subs      map[chan []byte]struct{}
	done      bool
	cancelled bool
	childPID  int
	doneCh    chan struct{}
	exit      HostExit
	cancel    context.CancelFunc

	input *cmdPtyInput
	ln    net.Listener
}

// RunHost is the `eluc cmd-host --dir <runDir>` command: it holds one run's pty
// so the command outlives the server that started it.
func RunHost(dir string) error {
	return runHost(dir, runPty, false)
}

// RunHostInProcess runs the same host server inside the caller's process. It is
// how a test answers a host without starting a binary: the pty run comes from
// the caller (the declared world).
func RunHostInProcess(dir string, run hostRunFunc) error {
	return runHost(dir, run, true)
}

func runHost(dir string, run hostRunFunc, inProcess bool) error {
	dir = filepath.Clean(dir)
	var meta models.RunMeta
	if err := readJSONFile(filepath.Join(dir, "meta.json"), &meta); err != nil {
		return fmt.Errorf("cmd host: read meta: %w", err)
	}
	if meta.RunID == "" {
		return errors.New("cmd host: run id is missing")
	}
	h := &hostServer{dir: dir, meta: meta, run: run, inProcess: inProcess, subs: map[chan []byte]struct{}{}}
	return h.serve(context.Background())
}

func (h *hostServer) serve(ctx context.Context) error {
	file, err := os.OpenFile(filepath.Join(h.dir, "out.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return fmt.Errorf("cmd host: open log: %w", err)
	}
	h.file = file
	h.log = &cmdLogWriter{file: file}
	h.input = newCmdPtyInput()
	var ln net.Listener
	if h.inProcess {
		// A test process has no real directory behind the declared filesystem,
		// so the in-process host listens on loopback instead of a socket file.
		ln, err = net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			_ = file.Close()
			return fmt.Errorf("cmd host: listen: %w", err)
		}
		h.addr = "tcp:" + ln.Addr().String()
	} else {
		ln, err = net.Listen("unix", filepath.Join(h.dir, hostSocketFile))
		if err != nil {
			_ = file.Close()
			return fmt.Errorf("cmd host: listen: %w", err)
		}
		_ = os.Chmod(filepath.Join(h.dir, hostSocketFile), 0o600)
		h.addr = "unix:" + filepath.Join(h.dir, hostSocketFile)
	}
	h.ln = ln
	h.announce(0)

	runCtx, cancel := context.WithCancel(ctx)
	h.cancel = cancel
	go h.accept()

	err = h.exec(runCtx)
	h.complete(err)

	_ = h.ln.Close()
	if !h.inProcess {
		_ = os.Remove(filepath.Join(h.dir, hostSocketFile))
	}
	_ = h.file.Close()
	return nil
}

// exec builds the run's pty spec the way executeRun does, so a host run and an
// in-process run start the same shell line on the same terminal.
func (h *hostServer) exec(ctx context.Context) error {
	baseEnv := os.Environ()
	shell := shellPolicy(envValue(baseEnv, "SHELL"))
	spec := RunSpec{
		Argv:    []string{shell, "-l", "-c", ptyRunScript, "eluc-cmd", h.meta.Cwd, h.meta.Command},
		Line:    h.meta.Command,
		Dir:     h.meta.Cwd,
		Env:     ptyEnv(baseEnv),
		Rows:    cmdtypes.PtyRows,
		Cols:    cmdtypes.PtyCols,
		Stdin:   h.input,
		Stdout:  h.log,
		Raw:     h,
		OnOpen:  h.setControl,
		OnStart: h.childStarted,
	}
	return h.run(ctx, spec)
}

// childStarted records the child's pid so the next server can check that this
// host still owns the process it claims to.
func (h *hostServer) childStarted(pid int) { h.announce(pid) }

// announce writes host.json: who this host is, how to reach it, and which
// child it holds. Written before the child exists (pid 0) and again with it,
// so a server that arrives mid-start still finds the address.
func (h *hostServer) announce(childPID int) {
	h.mu.Lock()
	if childPID > 0 {
		h.childPID = childPID
	}
	childPID = h.childPID
	h.mu.Unlock()
	info := HostInfo{
		Addr:      h.addr,
		HostPID:   os.Getpid(),
		ChildPID:  childPID,
		StartedAt: h.meta.StartedAt,
		Command:   h.meta.Command,
		Cwd:       h.meta.Cwd,
	}
	_ = writeJSONFile(filepath.Join(h.dir, hostInfoFile), info)
}

func (h *hostServer) setControl(c PtyControl) {
	h.mu.Lock()
	if h.done {
		h.mu.Unlock()
		return
	}
	h.control = c
	cols, rows := h.cols, h.rows
	h.mu.Unlock()
	if c != nil && cols > 0 && rows > 0 {
		_ = c.Resize(uint16(cols), uint16(rows))
	}
}

// Write takes the pty's raw output (RunSpec.Raw): it keeps the ring a viewer
// replays and fans the bytes out to the watchers.
func (h *hostServer) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	chunk := append([]byte(nil), p...)
	h.mu.Lock()
	if h.done {
		h.mu.Unlock()
		return len(p), nil
	}
	h.history = appendCmdTerminalHistory(h.history, p)
	for sub := range h.subs {
		select {
		case sub <- chunk:
		default:
		}
	}
	h.mu.Unlock()
	return len(p), nil
}

// complete records how the run ended, tells every watcher and stops the socket
// from answering anything but the final state.
func (h *hostServer) complete(err error) {
	status := cmdtypes.RunStatusExited
	code := 0
	switch {
	case h.stopped():
		status = cmdtypes.RunStatusStopped
	case err == nil:
	default:
		if exit, ok := exitCode(err); ok {
			code = exit
		} else {
			status = cmdtypes.RunStatusFailed
		}
	}
	truncated := false
	if h.log != nil {
		_, truncated = h.log.state()
	}
	exit := HostExit{
		Status:    string(status),
		ExitCode:  code,
		EndedAt:   time.Now().UTC().Format(time.RFC3339),
		Truncated: truncated,
	}
	_ = writeJSONFile(filepath.Join(h.dir, hostExitFile), exit)
	h.mu.Lock()
	h.done = true
	h.exit = exit
	h.subs = map[chan []byte]struct{}{}
	h.control = nil
	if h.doneCh != nil {
		close(h.doneCh)
	}
	h.mu.Unlock()
	h.input.Close()
}

func (h *hostServer) stopped() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.cancelled
}

func (h *hostServer) accept() {
	for {
		conn, err := h.ln.Accept()
		if err != nil {
			return
		}
		go h.handle(conn)
	}
}

func (h *hostServer) handle(conn net.Conn) {
	defer conn.Close()
	reader := bufio.NewReader(conn)
	line, err := reader.ReadBytes('\n')
	if err != nil {
		return
	}
	var req hostRequest
	if err := json.Unmarshal(line, &req); err != nil {
		writeHostFrame(conn, hostFrame{Op: hostOpFailure, Error: "invalid request"})
		return
	}
	switch req.Op {
	case hostOpStatus:
		h.mu.Lock()
		info := &HostInfo{
			Addr:      h.addr,
			HostPID:   os.Getpid(),
			ChildPID:  h.childPID,
			StartedAt: h.meta.StartedAt,
			Command:   h.meta.Command,
			Cwd:       h.meta.Cwd,
		}
		exit := h.exit
		done := h.done
		h.mu.Unlock()
		frame := hostFrame{Op: hostOpOK, Info: info}
		if done {
			frame.Exit = &exit
		}
		writeHostFrame(conn, frame)
	case hostOpStop:
		h.mu.Lock()
		cancel := h.cancel
		h.cancelled = true
		h.mu.Unlock()
		if cancel != nil {
			cancel()
		}
		writeHostFrame(conn, hostFrame{Op: hostOpOK})
	case hostOpInput:
		data, err := base64.StdEncoding.DecodeString(req.Data)
		if err != nil {
			writeHostFrame(conn, hostFrame{Op: hostOpFailure, Error: "invalid input"})
			return
		}
		if err := h.input.Write(context.Background(), data); err != nil {
			writeHostFrame(conn, hostFrame{Op: hostOpFailure, Error: "run is not accepting input"})
			return
		}
		writeHostFrame(conn, hostFrame{Op: hostOpOK})
	case hostOpResize:
		h.mu.Lock()
		control := h.control
		if req.Cols >= 2 && req.Cols <= 500 && req.Rows >= 1 && req.Rows <= 200 {
			h.cols, h.rows = req.Cols, req.Rows
		}
		done := h.done
		h.mu.Unlock()
		if done {
			writeHostFrame(conn, hostFrame{Op: hostOpFailure, Error: "terminal is closed"})
			return
		}
		if control != nil && req.Cols >= 2 && req.Rows >= 1 {
			_ = control.Resize(uint16(req.Cols), uint16(req.Rows))
		}
		writeHostFrame(conn, hostFrame{Op: hostOpOK})
	case hostOpWatch:
		h.watch(conn)
	default:
		writeHostFrame(conn, hostFrame{Op: hostOpFailure, Error: "unknown op"})
	}
}

// watch streams the run's raw output: the ring first, so a viewer that attaches
// late still sees what the terminal showed, then every chunk until the exit.
func (h *hostServer) watch(conn net.Conn) {
	sub := make(chan []byte, cmdtypes.TerminalQueue)
	h.mu.Lock()
	if h.done {
		exit := h.exit
		h.mu.Unlock()
		writeHostFrame(conn, hostFrame{Op: hostOpExit, Exit: &exit})
		return
	}
	backlog := append([]byte(nil), h.history...)
	h.subs[sub] = struct{}{}
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		delete(h.subs, sub)
		h.mu.Unlock()
	}()
	if len(backlog) > 0 {
		writeHostFrame(conn, hostFrame{Op: hostOpOut, Data: base64.StdEncoding.EncodeToString(backlog)})
	}
	for {
		select {
		case chunk, ok := <-sub:
			if !ok {
				return
			}
			if err := writeHostFrame(conn, hostFrame{Op: hostOpOut, Data: base64.StdEncoding.EncodeToString(chunk)}); err != nil {
				return
			}
		case <-h.finished():
			h.mu.Lock()
			exit := h.exit
			h.mu.Unlock()
			writeHostFrame(conn, hostFrame{Op: hostOpExit, Exit: &exit})
			return
		}
	}
}

// finished closes when the host's child is gone; watch uses it to send the exit.
func (h *hostServer) finished() <-chan struct{} {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.doneCh == nil {
		h.doneCh = make(chan struct{})
	}
	return h.doneCh
}

func writeHostFrame(conn net.Conn, frame hostFrame) error {
	data, err := json.Marshal(frame)
	if err != nil {
		return err
	}
	_, err = conn.Write(append(data, '\n'))
	return err
}
