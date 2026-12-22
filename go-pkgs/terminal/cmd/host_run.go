package cmd

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/xhd2015/dot-pkgs/go-pkgs/pathfmt"
	"github.com/xhd2015/dot-pkgs/go-pkgs/terminal/cmd/models"
	cmdtypes "github.com/xhd2015/dot-pkgs/go-pkgs/terminal/cmd/types"
)

// hostControl is the resize handle of a run whose pty lives in its host.
type hostControl struct{ host *hostClient }

func (c hostControl) Resize(cols, rows uint16) error { return c.host.Resize(int(cols), int(rows)) }

// startHostRun starts a detached run: the command runs inside a host of its
// own, so it keeps the pty and out.log after this server exits. The returned
// run is already running; the client follows the log from cursor 0.
func (e *Engine) startHostRun(scope models.Scope, workspace, command, tab, lifetime string) (*cmdRun, error) {
	contentDir, err := e.scopeDir(scope)
	if err != nil {
		return nil, err
	}
	e.pruneCmdRuns(contentDir)
	runID := e.newRunID()
	dir := filepath.Join(contentDir, runID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	run := &cmdRun{
		dir:        dir,
		sessionKey: scope.SessionKey,
		terminal:   newCmdTerminal(),
		done:       make(chan struct{}),
		meta: models.RunMeta{
			RunID:      runID,
			Command:    command,
			Cwd:        workspace,
			CwdDisplay: pathfmt.TildeHome(workspace),
			StartedAt:  time.Now().UTC().Format(time.RFC3339),
			Status:     cmdtypes.RunStatusRunning,
			Tab:        tab,
			Lifetime:   lifetime,
		},
	}
	e.registerRun(run)
	if e.opts.OnStart != nil {
		e.opts.OnStart(scope)
	}
	_ = writeJSONFile(filepath.Join(dir, "meta.json"), run.meta)
	// Spawn and attach before returning: a caller that stops or detaches the run
	// right after starting it must find the host that holds its pty.
	if err := e.opts.SpawnHost(dir); err != nil {
		e.settleHostFailure(scope, run, err)
		close(run.done)
		return nil, internalErr(err.Error())
	}
	host, err := e.waitHost(dir)
	if err != nil {
		// The child may have ended before the socket answered: the record it
		// left is the truth, not the failed dial.
		if exit, exitErr := readHostExit(dir); exitErr == nil {
			e.settleFromExit(scope, run, exit)
			close(run.done)
			return run, nil
		}
		e.settleHostFailure(scope, run, err)
		close(run.done)
		return nil, internalErr(err.Error())
	}
	run.mu.Lock()
	run.host = host
	run.mu.Unlock()
	// The child is the host's, not ours: record its pid so a card can name the
	// process this run is (and a later server can show it before adopting).
	if status, statusErr := host.Status(); statusErr == nil && status.Info.ChildPID > 0 {
		run.update(func(meta *models.RunMeta) { meta.PID = status.Info.ChildPID })
	}
	go func() {
		defer close(run.done)
		e.watchHost(scope, context.Background(), run, host)
	}()
	return run, nil
}

// waitHost waits for a spawn just made to announce itself: the process writes
// host.json after its listener is up, so the first dial can arrive too early.
func (e *Engine) waitHost(dir string) (*hostClient, error) {
	var last error
	for attempt := 0; attempt < 300; attempt++ {
		host, err := dialHost(dir)
		if err == nil {
			if _, statusErr := host.Status(); statusErr == nil {
				return host, nil
			} else {
				last = statusErr
			}
		} else {
			last = err
		}
		time.Sleep(10 * time.Millisecond)
	}
	if last == nil {
		last = errors.New("host did not answer")
	}
	return nil, last
}

// settleFromExit finalizes a run whose host is gone: the record the host wrote
// is how it ended, and no live attachment survives it.
func (e *Engine) settleFromExit(scope models.Scope, run *cmdRun, exit HostExit) {
	run.terminal.finish()
	final := run.update(func(meta *models.RunMeta) {
		meta.Status = cmdtypes.RunStatus(exit.Status)
		meta.ExitCode = exit.ExitCode
		meta.EndedAt = exit.EndedAt
		meta.Truncated = exit.Truncated
	})
	if e.opts.OnFinish != nil {
		e.opts.OnFinish(scope, final)
	}
	e.releaseRun(run)
}

func (e *Engine) settleHostFailure(scope models.Scope, run *cmdRun, err error) {
	final := run.update(func(meta *models.RunMeta) {
		meta.Status = cmdtypes.RunStatusFailed
		meta.Error = err.Error()
		meta.EndedAt = time.Now().UTC().Format(time.RFC3339)
	})
	if e.opts.OnFinish != nil {
		e.opts.OnFinish(scope, final)
	}
	e.releaseRun(run)
}

// watchHost follows one host's raw output into the run's terminal ring and
// finalizes the meta from the host's exit record.
func (e *Engine) watchHost(scope models.Scope, ctx context.Context, run *cmdRun, host *hostClient) {
	chunks, exits, err := host.watch(ctx)
	if err != nil {
		if exit, exitErr := readHostExit(run.dir); exitErr == nil {
			e.settleFromExit(scope, run, exit)
			return
		}
		e.settleHostFailure(scope, run, err)
		return
	}
	go func() {
		for chunk := range chunks {
			_, _ = run.terminal.Write(chunk)
		}
	}()
	run.terminal.setControl(hostControl{host})
	exit, ok := <-exits
	if !ok {
		if rec, recErr := readHostExit(run.dir); recErr == nil {
			e.settleFromExit(scope, run, rec)
			return
		}
		run.terminal.finish()
		return
	}
	e.settleFromExit(scope, run, exit)
}

// resumeHostRun brings a detached run back into memory: same record, same
// host, and the evidence that this server did not start it.
func (e *Engine) resumeHostRun(meta models.RunMeta, dir string, host *hostClient) {
	meta.Adopted = true
	run := &cmdRun{
		dir:        dir,
		host:       host,
		terminal:   newCmdTerminal(),
		done:       make(chan struct{}),
		meta:       meta,
		sessionKey: "",
	}
	e.registerRun(run)
	_ = writeJSONFile(filepath.Join(dir, "meta.json"), meta)
	go func() {
		defer close(run.done)
		e.watchHost(models.Scope{}, context.Background(), run, host)
	}()
}

// adopt brings a run this engine does not hold in memory back in line with the
// host that may still own it. A detached run is adopted; an attached one is
// reclaimed (it must not outlive the server that started it); a host that is
// gone leaves its exit.json as the answer.
func (e *Engine) adopt(dir string, meta models.RunMeta) models.RunMeta {
	if meta.Status != cmdtypes.RunStatusRunning || e.runByID(meta.RunID) != nil {
		return meta
	}
	runDir := filepath.Join(dir, meta.RunID)
	host, err := dialHost(runDir)
	if err != nil {
		if exit, exitErr := readHostExit(runDir); exitErr == nil {
			return settleRunMeta(runDir, meta, exit)
		}
		return meta
	}
	status, err := host.Status()
	if err != nil {
		if exit, exitErr := readHostExit(runDir); exitErr == nil {
			return settleRunMeta(runDir, meta, exit)
		}
		return meta
	}
	if status.Exit != nil {
		return settleRunMeta(runDir, meta, *status.Exit)
	}
	if meta.Lifetime != LifetimeDetached {
		_ = host.Stop()
		return settleRunMeta(runDir, meta, HostExit{Status: string(cmdtypes.RunStatusStopped), EndedAt: time.Now().UTC().Format(time.RFC3339)})
	}
	if e.opts.Alive != nil && status.Info.HostPID > 0 && !e.opts.Alive(status.Info.HostPID) {
		return meta
	}
	if status.Info.ChildPID > 0 {
		meta.PID = status.Info.ChildPID
	}
	e.resumeHostRun(meta, runDir, host)
	if run := e.runByID(meta.RunID); run != nil {
		return run.snapshot()
	}
	return meta
}

func settleRunMeta(runDir string, meta models.RunMeta, exit HostExit) models.RunMeta {
	meta.Status = cmdtypes.RunStatus(exit.Status)
	meta.ExitCode = exit.ExitCode
	meta.EndedAt = exit.EndedAt
	meta.Truncated = exit.Truncated
	_ = writeJSONFile(filepath.Join(runDir, "meta.json"), meta)
	return meta
}

// ensureRun answers the run with this id, adopting the detached host that still
// owns it when this server has not met it yet.
func (e *Engine) ensureRun(dir, runID string) *cmdRun {
	if run := e.runByID(runID); run != nil {
		return run
	}
	meta, err := readCmdMeta(dir, runID)
	if err != nil {
		return nil
	}
	e.adopt(dir, meta)
	return e.runByID(runID)
}

// Shutdown stops the runs that die with this server. A detached run is left
// running for the next server to adopt.
func (e *Engine) Shutdown(ctx context.Context) {
	if e == nil {
		return
	}
	e.runsMu.RLock()
	runs := make([]*cmdRun, 0, len(e.byID))
	for _, run := range e.byID {
		runs = append(runs, run)
	}
	e.runsMu.RUnlock()
	for _, run := range runs {
		if run.snapshot().Lifetime == LifetimeDetached {
			continue
		}
		e.stopCmdRun(run)
	}
	deadline := time.Now().Add(2 * time.Second)
	for _, run := range runs {
		if run.snapshot().Lifetime == LifetimeDetached {
			continue
		}
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return
		}
		select {
		case <-run.done:
		case <-ctx.Done():
			return
		case <-time.After(remaining):
		}
	}
}

// SetLifetime changes what a live run's exit means: attached is stopped with
// this server, detached keeps going. A run started attached already holds its
// pty in this process, so it cannot be handed over after the fact.
func (e *Engine) SetLifetime(ctx context.Context, target models.Target, runID, lifetime string) (models.RunMeta, error) {
	scope, err := e.resolveTarget(ctx, target)
	if err != nil {
		return models.RunMeta{}, err
	}
	value, err := normalizeLifetime(lifetime)
	if err != nil {
		return models.RunMeta{}, err
	}
	dir, err := e.scopeDir(scope)
	if err != nil {
		return models.RunMeta{}, internalErr(err.Error())
	}
	runID = strings.TrimSpace(runID)
	if !cmdtypes.IsRunID(runID) {
		return models.RunMeta{}, badRequest("invalid run id")
	}
	run := e.ensureRun(dir, runID)
	if run == nil {
		return models.RunMeta{}, notFound("run not found")
	}
	meta := run.snapshot()
	if meta.Status != cmdtypes.RunStatusRunning {
		return models.RunMeta{}, conflict("a finished run keeps the lifetime it ran with")
	}
	if value == LifetimeDetached {
		run.mu.Lock()
		host := run.host
		run.mu.Unlock()
		if host == nil {
			// No host: the pty is this process's, and leaving it behind is not
			// something a flag can change after the fact.
			return models.RunMeta{}, conflict("this command runs inside Eluc; detach applies to the next command")
		}
	}
	return run.update(func(m *models.RunMeta) { m.Lifetime = value }), nil
}
