package cmd

import (
	"context"
	"crypto/rand"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/xhd2015/dot-pkgs/go-pkgs/pathfmt"
	"github.com/xhd2015/dot-pkgs/go-pkgs/terminal/cmd/models"
	cmdtypes "github.com/xhd2015/dot-pkgs/go-pkgs/terminal/cmd/types"
)

// Options are the host-provided seams for one Engine. DataDir and Resolve are
// required; the rest default to the package behavior.
type Options struct {
	DataDir   func() (string, error)
	Resolve   func(ctx context.Context, t models.Target) (models.Scope, error)
	Workspace func(ctx context.Context, s models.Scope) (string, error)
	Run       RunFunc
	OnStart   func(models.Scope)
	OnFinish  func(models.Scope, models.RunMeta)
	BaseEnv   func() []string
	ShellFor  func(configured string) string
	// HistoryFiles and HomeDir configure shell history discovery.
	HistoryFiles func() []string
	HomeDir      func() (string, error)
	Getenv       func(string) string
	// SpawnHost starts one run's host for a detached run: the process that
	// keeps the pty and out.log after this one exits. Nil means this host has
	// no host process to offer, and a detached run is refused.
	SpawnHost func(dir string) error
	// Alive reports whether a pid is still there. Nil asks the operating
	// system; a test supplies the answer instead.
	Alive func(pid int) bool
}

// Error is an engine failure classified with an ErrorKind so a transport
// adapter can choose a status code without parsing the message.
type Error struct {
	Kind    cmdtypes.ErrorKind
	Message string
}

func (e *Error) Error() string { return e.Message }

func newError(kind cmdtypes.ErrorKind, message string) *Error {
	return &Error{Kind: kind, Message: message}
}

func badRequest(message string) error { return newError(cmdtypes.ErrorKindBadRequest, message) }
func notFound(message string) error   { return newError(cmdtypes.ErrorKindNotFound, message) }
func conflict(message string) error   { return newError(cmdtypes.ErrorKindConflict, message) }
func internalErr(message string) error {
	return newError(cmdtypes.ErrorKindInternal, message)
}

// Engine owns one host's Cmd runs, cwd state and caches.
type Engine struct {
	opts Options

	runsMu      sync.RWMutex
	byID        map[string]*cmdRun
	bySession   map[string]*cmdRun
	historyMu   sync.Mutex
	historyKey  string
	historyList []models.CatalogItem
}

// New builds an Engine. The caller must supply DataDir and Resolve.
func New(opts Options) *Engine {
	if opts.Run == nil {
		opts.Run = runPty
	}
	if opts.BaseEnv == nil {
		opts.BaseEnv = os.Environ
	}
	if opts.ShellFor == nil {
		opts.ShellFor = shellPolicy
	}
	if opts.HistoryFiles == nil {
		opts.HistoryFiles = defaultHistoryFiles(opts)
	}
	if opts.HomeDir == nil {
		opts.HomeDir = os.UserHomeDir
	}
	if opts.Getenv == nil {
		opts.Getenv = os.Getenv
	}
	return &Engine{
		opts:      opts,
		byID:      map[string]*cmdRun{},
		bySession: map[string]*cmdRun{},
	}
}

// SessionKey returns the stable transcript key for an agent session.
// Keep the exact hash used by the pre-extraction eluc implementation so old
// run directories remain readable.
func SessionKey(runner, sessionID string) string {
	sum := sha1.Sum([]byte(runner + "\x00" + sessionID))
	return hex.EncodeToString(sum[:8])
}

// DirKey returns the stable transcript key for a directory-keyed tab.
func DirKey(absDir string) string {
	sum := sha1.Sum([]byte("dir\x00" + absDir))
	return "dir-" + hex.EncodeToString(sum[:8])
}

func (e *Engine) dataDir() (string, error) {
	if e.opts.DataDir == nil {
		return "", errors.New("cmd: DataDir is not configured")
	}
	return e.opts.DataDir()
}

func (e *Engine) scopeDir(scope models.Scope) (string, error) {
	base, err := e.dataDir()
	if err != nil {
		return "", err
	}
	if scope.Key == "" {
		return "", errors.New("cmd: empty scope key")
	}
	return filepath.Join(base, "cmd", scope.Key), nil
}

func (e *Engine) resolveTarget(ctx context.Context, target models.Target) (models.Scope, error) {
	if e.opts.Resolve == nil {
		return models.Scope{}, internalErr("cmd: Resolve is not configured")
	}
	scope, err := e.opts.Resolve(ctx, target)
	if err != nil {
		var ce *Error
		if errors.As(err, &ce) {
			return models.Scope{}, err
		}
		return models.Scope{}, badRequest(err.Error())
	}
	if scope.Key == "" {
		return models.Scope{}, internalErr("cmd: resolver returned an empty scope key")
	}
	return scope, nil
}

func (e *Engine) workspaceFor(ctx context.Context, scope models.Scope) (string, error) {
	if scope.FixedDir != "" {
		return scope.FixedDir, nil
	}
	if e.opts.Workspace == nil {
		return "", errors.New("session workspace is unavailable")
	}
	workspace, err := e.opts.Workspace(ctx, scope)
	if err != nil {
		return "", fmt.Errorf("cannot read session workspace: %w", err)
	}
	workspace = expandTilde(strings.TrimSpace(workspace))
	if workspace == "" || !filepath.IsAbs(workspace) {
		return "", errors.New("session workspace is unavailable")
	}
	info, err := os.Stat(workspace)
	if err != nil || !info.IsDir() {
		return "", errors.New("session workspace is unavailable")
	}
	return workspace, nil
}

func (e *Engine) workspaceOrEmpty(ctx context.Context, scope models.Scope) string {
	workspace, err := e.workspaceFor(ctx, scope)
	if err != nil {
		return ""
	}
	return workspace
}

type cmdRun struct {
	mu         sync.Mutex
	meta       models.RunMeta
	host       *hostClient
	dir        string
	sessionKey string
	log        *cmdLogWriter
	input      *cmdPtyInput
	terminal   *cmdTerminal
	cancel     context.CancelFunc
	done       chan struct{}
}

func (r *cmdRun) snapshot() models.RunMeta {
	r.mu.Lock()
	defer r.mu.Unlock()
	meta := r.meta
	// A host-backed run takes input over its host's socket, so the pty it holds
	// is the thing that answers "can this run be typed into".
	meta.TtyInput = (r.input != nil || r.host != nil) && r.meta.Status == cmdtypes.RunStatusRunning
	return meta
}

func (r *cmdRun) update(fn func(*models.RunMeta)) models.RunMeta {
	r.mu.Lock()
	defer r.mu.Unlock()
	fn(&r.meta)
	// Best effort: a missing meta.json only costs the run its durability.
	_ = writeJSONFile(filepath.Join(r.dir, "meta.json"), r.meta)
	return r.meta
}

func (e *Engine) registerRun(run *cmdRun) {
	e.runsMu.Lock()
	e.byID[run.meta.RunID] = run
	if run.sessionKey != "" {
		e.bySession[run.sessionKey] = run
	}
	e.runsMu.Unlock()
}

func (e *Engine) releaseRun(run *cmdRun) {
	e.runsMu.Lock()
	if run.sessionKey != "" && e.bySession[run.sessionKey] == run {
		delete(e.bySession, run.sessionKey)
	}
	e.runsMu.Unlock()
}

func (e *Engine) runByID(runID string) *cmdRun {
	e.runsMu.RLock()
	defer e.runsMu.RUnlock()
	return e.byID[runID]
}

// SessionRunning reports whether this agent session has a live Cmd process.
func (e *Engine) SessionRunning(runner, sessionID string) bool {
	key := runner + "\x00" + sessionID
	e.runsMu.RLock()
	run := e.bySession[key]
	e.runsMu.RUnlock()
	if run == nil {
		return false
	}
	return run.snapshot().Status == cmdtypes.RunStatusRunning
}

// reportedStatus is the status a reader should see. A run whose meta still
// says running but whose process is no longer in memory outlived a server
// restart: nobody can follow it, so it is reported as abandoned.
func (e *Engine) reportedStatus(meta models.RunMeta) cmdtypes.RunStatus {
	if meta.Status == cmdtypes.RunStatusRunning && e.runByID(meta.RunID) == nil {
		return cmdtypes.RunStatusAbandoned
	}
	return meta.Status
}

func (e *Engine) newRunID() string {
	// The dot in the layout is what makes the nanoseconds render at all.
	stamp := strings.Replace(time.Now().UTC().Format("20060102-150405.000000000"), ".", "-", 1)
	suffix := make([]byte, 2)
	if _, err := rand.Read(suffix); err != nil {
		return stamp + "-0000"
	}
	return stamp + "-" + hex.EncodeToString(suffix)
}

func exitCode(err error) (int, bool) {
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode(), true
	}
	var coder interface{ ExitCode() int }
	if errors.As(err, &coder) {
		return coder.ExitCode(), true
	}
	return 0, false
}

// startCmdRun spawns the command and returns as soon as it is running; the
// client follows the log from cursor 0.
func (e *Engine) startCmdRun(scope models.Scope, workspace, command, tab, lifetime string) (*cmdRun, error) {
	if e.opts.SpawnHost != nil {
		// One execution path: every run gets a host, and the lifetime only says
		// who stops it. A run that started attached can then be detached while
		// it is still running — the pty was never this process's to lose.
		return e.startHostRun(scope, workspace, command, tab, lifetime)
	}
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
	file, err := os.OpenFile(filepath.Join(dir, "out.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, err
	}
	runCtx, cancel := context.WithCancel(context.Background())
	input := newCmdPtyInput()
	terminal := newCmdTerminal()
	run := &cmdRun{
		dir:        dir,
		sessionKey: scope.SessionKey,
		log:        &cmdLogWriter{file: file},
		input:      input,
		terminal:   terminal,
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
		cancel: cancel,
	}
	e.registerRun(run)
	if e.opts.OnStart != nil {
		e.opts.OnStart(scope)
	}
	_ = writeJSONFile(filepath.Join(dir, "meta.json"), run.meta)
	go func() {
		defer close(run.done)
		err := e.executeRun(runCtx, workspace, command, run.log, input, terminal, terminal.setControl, func(pid int) {
			run.update(func(meta *models.RunMeta) { meta.PID = pid })
		})
		run.clearInput()
		terminal.finish()
		_, truncated := run.log.state()
		_ = file.Close()
		status := cmdtypes.RunStatusExited
		code := 0
		message := ""
		switch {
		case runCtx.Err() != nil:
			status = cmdtypes.RunStatusStopped
		case err == nil:
		default:
			if exit, ok := exitCode(err); ok {
				code = exit
				message = strings.TrimSpace(err.Error())
			} else {
				status = cmdtypes.RunStatusFailed
				message = err.Error()
			}
		}
		final := run.update(func(meta *models.RunMeta) {
			meta.Status = status
			meta.ExitCode = code
			meta.Truncated = truncated
			meta.EndedAt = time.Now().UTC().Format(time.RFC3339)
			meta.Error = message
		})
		if e.opts.OnFinish != nil {
			e.opts.OnFinish(scope, final)
		}
		e.releaseRun(run)
	}()
	return run, nil
}

func (e *Engine) executeRun(ctx context.Context, workspace, command string, sink io.Writer, input io.Reader, raw io.Writer, onOpen func(PtyControl), onStart func(pid int)) error {
	baseEnv := e.opts.BaseEnv()
	shell := e.opts.ShellFor(envValue(baseEnv, "SHELL"))
	spec := RunSpec{
		Argv:    []string{shell, "-l", "-c", ptyRunScript, "eluc-cmd", workspace, command},
		Line:    command,
		Dir:     workspace,
		Env:     ptyEnv(baseEnv),
		Rows:    cmdtypes.PtyRows,
		Cols:    cmdtypes.PtyCols,
		Stdin:   input,
		Stdout:  sink,
		OnOpen:  onOpen,
		OnStart: onStart,
	}
	if raw != nil {
		spec.Raw = raw
	}
	return e.opts.Run(ctx, spec)
}

func (e *Engine) stopCmdRun(run *cmdRun) {
	run.mu.Lock()
	status := run.meta.Status
	host := run.host
	run.mu.Unlock()
	if status != cmdtypes.RunStatusRunning {
		return
	}
	if host != nil {
		_ = host.Stop()
		return
	}
	if run.cancel != nil {
		run.cancel()
	}
}

func (e *Engine) waitCmdRun(ctx context.Context, run *cmdRun) {
	if run.snapshot().Status != cmdtypes.RunStatusRunning {
		return
	}
	timer := time.NewTimer(15 * time.Second)
	defer timer.Stop()
	select {
	case <-run.done:
	case <-ctx.Done():
	case <-timer.C:
	}
}

// Start resolves the target and starts one command in the requested (or
// current) working directory, attached: it dies with this server.
func (e *Engine) Start(ctx context.Context, target models.Target, command, cwd, tab string) (models.RunMeta, error) {
	return e.startCmd(ctx, target, command, cwd, tab, LifetimeAttached)
}

// StartWithLifetime is Start with the lifetime the caller chose. Detached
// hands the run to a host so a command can outlive this server.
func (e *Engine) StartWithLifetime(ctx context.Context, target models.Target, command, cwd, tab, lifetime string) (models.RunMeta, error) {
	value, err := normalizeLifetime(lifetime)
	if err != nil {
		return models.RunMeta{}, err
	}
	if value == LifetimeDetached && e.opts.SpawnHost == nil {
		return models.RunMeta{}, conflict("detached runs need a host process, which this server does not have")
	}
	return e.startCmd(ctx, target, command, cwd, tab, value)
}

func (e *Engine) startCmd(ctx context.Context, target models.Target, command, cwd, tab, lifetime string) (models.RunMeta, error) {
	scope, err := e.resolveTarget(ctx, target)
	if err != nil {
		return models.RunMeta{}, err
	}
	command = strings.TrimSpace(command)
	if command == "" {
		return models.RunMeta{}, badRequest("command is required")
	}
	if len(command) > 4096 || strings.ContainsAny(command, "\x00") {
		return models.RunMeta{}, badRequest("command is too long")
	}
	workspace := ""
	if strings.TrimSpace(cwd) != "" {
		expanded, err := expandDir(cwd, "")
		if err != nil {
			return models.RunMeta{}, badRequest(err.Error())
		}
		workspace = expanded
	} else {
		selected, err := e.scopeSelection(ctx, scope)
		if err != nil {
			return models.RunMeta{}, conflict(err.Error())
		}
		// No substitution: a remembered directory that has gone is reported,
		// not replaced by the workspace.
		if !dirExists(selected) {
			return models.RunMeta{}, conflict("directory is unavailable: " + selected)
		}
		workspace = selected
	}
	run, err := e.startCmdRun(scope, workspace, command, normalizeTab(tab), lifetime)
	if err != nil {
		return models.RunMeta{}, internalErr(err.Error())
	}
	return run.snapshot(), nil
}

// Read returns the bytes after cursor plus the run's status.
func (e *Engine) Read(ctx context.Context, target models.Target, runID string, cursor int64) (models.RunChunk, error) {
	scope, err := e.resolveTarget(ctx, target)
	if err != nil {
		return models.RunChunk{}, err
	}
	dir, err := e.scopeDir(scope)
	if err != nil {
		return models.RunChunk{}, internalErr(err.Error())
	}
	runID = strings.TrimSpace(runID)
	if !cmdtypes.IsRunID(runID) {
		return models.RunChunk{}, badRequest("invalid run id")
	}
	var meta models.RunMeta
	if run := e.runByID(runID); run != nil {
		meta = run.snapshot()
		if run.log != nil {
			if _, truncated := run.log.state(); truncated {
				meta.Truncated = true
			}
		}
	} else {
		meta, err = readCmdMeta(dir, runID)
		if err != nil {
			return models.RunChunk{}, notFound("run not found")
		}
		meta = e.adopt(dir, meta)
	}
	chunk, err := cmdChunk(dir, meta, cursor)
	if err != nil {
		return models.RunChunk{}, internalErr(err.Error())
	}
	chunk.Status = e.reportedStatus(meta)
	return chunk, nil
}

// Stop cancels a live run and waits briefly for it to exit.
func (e *Engine) Stop(ctx context.Context, target models.Target, runID string) (models.RunMeta, error) {
	scope, err := e.resolveTarget(ctx, target)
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
	e.stopCmdRun(run)
	e.waitCmdRun(ctx, run)
	return run.snapshot(), nil
}

// Input types bytes into one live run's terminal.
func (e *Engine) Input(ctx context.Context, target models.Target, runID, data string) (models.RunMeta, error) {
	scope, err := e.resolveTarget(ctx, target)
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
	if data == "" {
		return models.RunMeta{}, badRequest("input is required")
	}
	if len(data) > cmdtypes.InputMax {
		return models.RunMeta{}, badRequest("input is too long")
	}
	run := e.ensureRun(dir, runID)
	if run == nil {
		return models.RunMeta{}, notFound("run not found")
	}
	if err := run.writeInput(ctx, []byte(data)); err != nil {
		return models.RunMeta{}, conflict("run is not accepting input")
	}
	return run.snapshot(), nil
}

// Commands returns the palette catalog for one tab.
func (e *Engine) Commands(ctx context.Context, target models.Target, cwd, tab string) (models.Catalog, error) {
	scope, err := e.resolveTarget(ctx, target)
	if err != nil {
		return models.Catalog{}, err
	}
	dir, err := e.scopeDir(scope)
	if err != nil {
		return models.Catalog{}, internalErr(err.Error())
	}
	tab = normalizeTab(tab)
	cwdPath := e.scopeCwd(ctx, scope, cwd)
	var cwdView *models.CwdView
	if cwdPath != "" {
		state := readCwdState(dir)
		view := e.cwdViewFor(ctx, scope, cwdPath, state)
		cwdView = &view
	}
	return models.Catalog{
		Recent:   e.recentRuns(dir, tab),
		History:  []models.CatalogItem{},
		Commands: workspaceCommands(cwdPath),
		Cwd:      cwdView,
	}, nil
}

// History returns the host shell's recent commands.
func (e *Engine) History(ctx context.Context, target models.Target) ([]models.CatalogItem, error) {
	if _, err := e.resolveTarget(ctx, target); err != nil {
		return nil, err
	}
	items := e.shellHistory()
	if len(items) > cmdtypes.HistoryResponseLimit {
		items = items[:cmdtypes.HistoryResponseLimit]
	}
	return items, nil
}

// Suggest returns one ranked page of command/path suggestions.
func (e *Engine) Suggest(ctx context.Context, target models.Target, q string, offset, limit int, cd bool, cwd, tab string) (models.SuggestPage, error) {
	scope, err := e.resolveTarget(ctx, target)
	if err != nil {
		return models.SuggestPage{}, err
	}
	tab = normalizeTab(tab)
	cwdPath := e.scopeCwd(ctx, scope, cwd)
	items, candidates := e.suggestRanked(ctx, scope, cwdPath, q, cd, tab)
	return suggestPage(items, candidates, q, offset, limit), nil
}

// Clear removes one tab's runs and returns its now-empty recent list.
func (e *Engine) Clear(ctx context.Context, target models.Target, tab string) (models.Catalog, error) {
	scope, err := e.resolveTarget(ctx, target)
	if err != nil {
		return models.Catalog{}, err
	}
	dir, err := e.scopeDir(scope)
	if err != nil {
		return models.Catalog{}, internalErr(err.Error())
	}
	tab = normalizeTab(tab)
	e.clearRuns(dir, tab)
	return models.Catalog{
		Recent:   e.recentRuns(dir, tab),
		History:  []models.CatalogItem{},
		Commands: []models.CatalogItem{},
	}, nil
}

// Cwd returns the working directory a Cmd tab addresses and its recent
// directories. cwd is the tab's pinned path, when the caller has one; the
// answer names that path even if it has gone, with Available saying so.
func (e *Engine) Cwd(ctx context.Context, target models.Target, cwd string) (models.CwdView, error) {
	scope, err := e.resolveTarget(ctx, target)
	if err != nil {
		return models.CwdView{}, err
	}
	selected := e.scopeCwd(ctx, scope, cwd)
	if selected == "" {
		return models.CwdView{}, conflict("directory is required")
	}
	dir, err := e.scopeDir(scope)
	if err != nil {
		return models.CwdView{}, internalErr(err.Error())
	}
	state := readCwdState(dir)
	return e.cwdViewFor(ctx, scope, selected, state), nil
}

// SetCwd moves the effective cwd, honoring a tab's frozen base and cd --main.
// Cwd (when set) is the caller's own base, leaving the session-level cwd alone.
// Dir (when set) addresses a directory-keyed scope.
func (e *Engine) SetCwd(ctx context.Context, target models.Target, path string, main bool, cwdBase string) (models.CwdView, error) {
	scope, err := e.resolveTarget(ctx, target)
	if err != nil {
		return models.CwdView{}, err
	}
	dir, err := e.scopeDir(scope)
	if err != nil {
		return models.CwdView{}, internalErr(err.Error())
	}
	if main {
		// `cd --main` resolves the main checkout of where this request is. A
		// base that has gone has no repository to find: say so, rather than
		// moving the tab to a directory the reader never chose.
		base := strings.TrimSpace(cwdBase)
		if base != "" {
			expanded, err := expandDir(base, "")
			if err != nil {
				return models.CwdView{}, badRequest(err.Error())
			}
			base = expanded
		} else {
			selected, err := e.scopeSelection(ctx, scope)
			if err != nil {
				return models.CwdView{}, badRequest(err.Error())
			}
			if !dirExists(selected) {
				return models.CwdView{}, badRequest("directory is unavailable: " + selected)
			}
			base = selected
		}
		mainPath, err := cmdMainCheckoutFor(base)
		if err != nil {
			return models.CwdView{}, badRequest(err.Error())
		}
		state := readCwdState(dir)
		if strings.TrimSpace(cwdBase) == "" {
			state.Cwd = mainPath
			state.Recent = rememberCwd(state.Recent, mainPath)
			if err := writeCwdState(dir, state); err != nil {
				return models.CwdView{}, internalErr(err.Error())
			}
		}
		return e.cwdViewFor(ctx, scope, mainPath, state), nil
	}
	if strings.TrimSpace(cwdBase) != "" {
		// The pinned base only has to resolve, not to exist: an absolute path
		// the reader picked from the missing chip is still a valid move.
		base, err := normalizeDir(cwdBase, "")
		if err != nil {
			return models.CwdView{}, badRequest(err.Error())
		}
		tabCwd, err := expandDir(path, base)
		if err != nil {
			return models.CwdView{}, badRequest(err.Error())
		}
		state := readCwdState(dir)
		dirKeyed := scope.FixedDir != ""
		if dirKeyed {
			state.Cwd = tabCwd
		}
		state.Recent = rememberCwd(state.Recent, tabCwd)
		if dirKeyed {
			if err := writeCwdState(dir, state); err != nil {
				return models.CwdView{}, internalErr(err.Error())
			}
		}
		return e.cwdViewFor(ctx, scope, tabCwd, state), nil
	}
	view, err := e.setCwd(ctx, scope, path)
	if err != nil {
		return models.CwdView{}, badRequest(err.Error())
	}
	return view, nil
}
