package cmd

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// PtyControl is a live terminal's window. It is an interface so a host can
// plug a PTY implementation or a test double.
type PtyControl interface {
	Resize(cols, rows uint16) error
}

// RunSpec is one command ready to run on a pseudo-terminal.
type RunSpec struct {
	Argv    []string
	Line    string
	Dir     string
	Env     []string
	Rows    uint16
	Cols    uint16
	Stdin   io.Reader
	Stdout  io.Writer
	Raw     io.Writer
	OnOpen  func(PtyControl)
	OnStart func(pid int)
}

// RunFunc executes one RunSpec to completion. A non-zero exit is returned as
// an error carrying the exit status.
type RunFunc func(ctx context.Context, spec RunSpec) error

// ptyEnv makes git and pagers behave as a log capture, not an interactive
// editor: PTY still reports a tty (so git log decorates), but vim/less never
// start. Later entries win over the inherited environment.
func ptyEnv(base []string) []string {
	return append(append([]string(nil), base...),
		"TERM=xterm-256color",
		"PAGER=cat",
		"GIT_PAGER=cat",
		"GIT_EDITOR=true",
		"GIT_SEQUENCE_EDITOR=true",
		"GIT_TERMINAL_PROMPT=0",
		"COLUMNS=120",
		"LINES=24",
	)
}

// envValue reads one key from an environment slice the way exec resolves
// duplicates: the last entry wins.
func envValue(env []string, key string) string {
	prefix := key + "="
	value := ""
	for _, entry := range env {
		if strings.HasPrefix(entry, prefix) {
			value = entry[len(prefix):]
		}
	}
	return value
}

// shellPolicy answers which shell a Cmd run is handed. Only bash and zsh,
// because the run fragment is a POSIX line those two parse; an absolute path,
// because a relative $SHELL names nothing that can be started; and a fallback
// to /bin/bash, which is the closest thing to "my terminal" that can run it.
func shellPolicy(configured string) string {
	fallback := "/bin/bash"
	raw := strings.TrimSpace(configured)
	if !filepath.IsAbs(raw) {
		return fallback
	}
	switch filepath.Base(raw) {
	case "bash", "zsh":
	default:
		return fallback
	}
	info, err := os.Stat(raw)
	if err != nil || info.IsDir() || info.Mode()&0o111 == 0 {
		return fallback
	}
	return raw
}

// ptyRunScript is what the login shell runs. The working directory and the
// command are positional arguments ($1, $2), never interpolated text, so
// quoting stays with the shell that already understands it; the cd puts the
// workspace back if the profile moved the shell somewhere else. -P keeps the
// working directory physical, even when the tab was opened through a symlink.
const ptyRunScript = `cd -P -- "$1" || exit 1
eval "$2"`
