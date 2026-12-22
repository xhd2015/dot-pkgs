package cmd

import (
	"context"
	"errors"
	"strings"
	"sync"

	"github.com/xhd2015/dot-pkgs/go-pkgs/terminal/cmd/models"
	cmdtypes "github.com/xhd2015/dot-pkgs/go-pkgs/terminal/cmd/types"
)

// errCmdTerminalClosed answers a control request on a run whose terminal is gone.
var errCmdTerminalClosed = errors.New("run terminal is closed")

// TerminalAttachment is one viewer's handle on a live run's terminal. The
// transport (WebSocket in terminal/cmd/http) owns framing, ping/pong and
// upgrade; the engine owns the ring buffer, subscribers and input/resize.
type TerminalAttachment struct {
	run     *cmdRun
	term    *cmdTerminal
	sub     *cmdTerminalSub
	backlog []byte
}

func (a *TerminalAttachment) Backlog() []byte       { return a.backlog }
func (a *TerminalAttachment) Chunks() <-chan []byte { return a.sub.chunks }
func (a *TerminalAttachment) Done() <-chan struct{} { return a.sub.done }
func (a *TerminalAttachment) Close()                { a.term.detach(a.sub) }
func (a *TerminalAttachment) Finished() bool        { return a.term.finished() }
func (a *TerminalAttachment) Resize(cols, rows int) error {
	return a.term.resize(cols, rows)
}
func (a *TerminalAttachment) WriteInput(ctx context.Context, data []byte) error {
	return a.run.writeInput(ctx, data)
}
func (a *TerminalAttachment) Snapshot() models.RunMeta { return a.run.snapshot() }

// ValidateTerminal checks the target, run id and live terminal before a
// transport upgrades its connection.
func (e *Engine) ValidateTerminal(ctx context.Context, target models.Target, runID string) error {
	scope, err := e.resolveTarget(ctx, target)
	if err != nil {
		return err
	}
	dir, err := e.scopeDir(scope)
	if err != nil {
		return internalErr(err.Error())
	}
	runID = strings.TrimSpace(runID)
	if !cmdtypes.IsRunID(runID) {
		return badRequest("invalid run id")
	}
	run := e.ensureRun(dir, runID)
	if run == nil || run.terminal == nil {
		return notFound("run not found")
	}
	if !run.snapshot().TtyInput {
		return conflict("run is not accepting terminal input")
	}
	return nil
}

// AttachTerminal attaches a viewer. ok is false when the terminal has already
// finished (the transport should tell the viewer the run exited).
func (e *Engine) AttachTerminal(runID string) (*TerminalAttachment, bool) {
	run := e.runByID(strings.TrimSpace(runID))
	if run == nil || run.terminal == nil {
		return nil, false
	}
	backlog, sub, ok := run.terminal.attach()
	if !ok {
		return nil, false
	}
	return &TerminalAttachment{run: run, term: run.terminal, sub: sub, backlog: backlog}, true
}

// cmdTerminal is the terminal side of one live Cmd run: a bounded ring of raw
// pty bytes a viewer can replay, the attached viewers, and the pty resize
// handle. It is ephemeral: nothing here is persisted or survives the run.
type cmdTerminal struct {
	mu      sync.Mutex
	history []byte
	subs    map[*cmdTerminalSub]struct{}
	control PtyControl
	cols    int
	rows    int
	done    bool
}

type cmdTerminalSub struct {
	chunks chan []byte
	done   chan struct{}
	once   sync.Once
}

func (s *cmdTerminalSub) close() {
	s.once.Do(func() { close(s.done) })
}

func newCmdTerminal() *cmdTerminal {
	return &cmdTerminal{subs: map[*cmdTerminalSub]struct{}{}}
}

// Write receives the pty's raw output through RunSpec.Raw. It never blocks the
// pty copier: a viewer whose queue is full is dropped.
func (t *cmdTerminal) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	chunk := append([]byte(nil), p...)
	t.mu.Lock()
	if t.done {
		t.mu.Unlock()
		return len(p), nil
	}
	t.history = appendCmdTerminalHistory(t.history, p)
	for sub := range t.subs {
		select {
		case sub.chunks <- chunk:
		default:
			delete(t.subs, sub)
			sub.close()
		}
	}
	t.mu.Unlock()
	return len(p), nil
}

func appendCmdTerminalHistory(history, p []byte) []byte {
	if len(p) >= cmdtypes.TerminalHistoryBytes {
		return append(history[:0], p[len(p)-cmdtypes.TerminalHistoryBytes:]...)
	}
	if len(history)+len(p) > cmdtypes.TerminalHistoryBytes {
		drop := len(history) + len(p) - cmdtypes.TerminalHistoryBytes
		n := copy(history, history[drop:])
		history = history[:n]
	}
	return append(history, p...)
}

// setControl is the RunSpec.OnOpen callback: remember the resize handle and
// apply a size a viewer asked for before the pty was ready.
func (t *cmdTerminal) setControl(c PtyControl) {
	t.mu.Lock()
	if t.done {
		t.mu.Unlock()
		return
	}
	t.control = c
	cols, rows := t.cols, t.rows
	t.mu.Unlock()
	if c != nil && cols > 0 && rows > 0 {
		_ = c.Resize(uint16(cols), uint16(rows))
	}
}

// resize applies a terminal viewer's fit to the shared pty.
func (t *cmdTerminal) resize(cols, rows int) error {
	if cols < 2 || cols > 500 || rows < 1 || rows > 200 {
		return nil
	}
	t.mu.Lock()
	if t.done {
		t.mu.Unlock()
		return errCmdTerminalClosed
	}
	t.cols, t.rows = cols, rows
	control := t.control
	t.mu.Unlock()
	if control == nil {
		return nil
	}
	return control.Resize(uint16(cols), uint16(rows))
}

func (t *cmdTerminal) attach() ([]byte, *cmdTerminalSub, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.done {
		return nil, nil, false
	}
	sub := &cmdTerminalSub{
		chunks: make(chan []byte, cmdtypes.TerminalQueue),
		done:   make(chan struct{}),
	}
	t.subs[sub] = struct{}{}
	backlog := append([]byte(nil), t.history...)
	return backlog, sub, true
}

func (t *cmdTerminal) detach(sub *cmdTerminalSub) {
	if sub == nil {
		return
	}
	t.mu.Lock()
	delete(t.subs, sub)
	t.mu.Unlock()
	sub.close()
}

// finish ends every attachment and drops the history once the run's process is
// gone. A later attach is refused; the transcript stays in out.log.
func (t *cmdTerminal) finish() {
	t.mu.Lock()
	if t.done {
		t.mu.Unlock()
		return
	}
	t.done = true
	subs := t.subs
	t.subs = map[*cmdTerminalSub]struct{}{}
	t.control = nil
	t.history = nil
	t.mu.Unlock()
	for sub := range subs {
		sub.close()
	}
}

func (t *cmdTerminal) finished() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.done
}
