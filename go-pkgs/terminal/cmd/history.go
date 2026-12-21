package cmd

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/xhd2015/dot-pkgs/go-pkgs/terminal/cmd/models"
	cmdtypes "github.com/xhd2015/dot-pkgs/go-pkgs/terminal/cmd/types"
)

func defaultHistoryFiles(opts Options) func() []string {
	getenv := opts.Getenv
	if getenv == nil {
		getenv = os.Getenv
	}
	homeDir := opts.HomeDir
	if homeDir == nil {
		homeDir = os.UserHomeDir
	}
	return func() []string {
		paths := make([]string, 0, 3)
		seen := map[string]bool{}
		add := func(raw string) {
			path := filepath.Clean(strings.TrimSpace(raw))
			if path == "" || path == "." || seen[path] {
				return
			}
			seen[path] = true
			paths = append(paths, path)
		}
		add(getenv("HISTFILE"))
		if home, err := homeDir(); err == nil && home != "" {
			add(filepath.Join(home, ".zsh_history"))
			add(filepath.Join(home, ".bash_history"))
		}
		return paths
	}
}

// DefaultHistoryFiles returns the shell history files for the current process:
// $HISTFILE, then ~/.zsh_history and ~/.bash_history.
func DefaultHistoryFiles() []string {
	return defaultHistoryFiles(Options{Getenv: os.Getenv, HomeDir: os.UserHomeDir})()
}

func historyCacheKey(paths []string) string {
	parts := make([]string, 0, len(paths))
	for _, path := range paths {
		info, err := os.Stat(path)
		if err != nil {
			parts = append(parts, path+":")
			continue
		}
		parts = append(parts, path+":"+strconv.FormatInt(info.ModTime().UnixNano(), 10)+":"+strconv.FormatInt(info.Size(), 10))
	}
	return strings.Join(parts, "|")
}

func (e *Engine) shellHistory() []models.CatalogItem {
	paths := e.opts.HistoryFiles()
	key := historyCacheKey(paths)
	e.historyMu.Lock()
	defer e.historyMu.Unlock()
	if e.historyKey == key && e.historyList != nil {
		return e.historyList
	}
	items := readCmdShellHistory(paths)
	e.historyKey = key
	e.historyList = items
	return items
}

func (e *Engine) resetHistoryCache() {
	e.historyMu.Lock()
	e.historyKey = ""
	e.historyList = nil
	e.historyMu.Unlock()
}

// ResetHistoryCache drops the memoized shell history so the next catalog read
// re-reads the files.
func (e *Engine) ResetHistoryCache() { e.resetHistoryCache() }

func historyKind(path string) string {
	base := strings.ToLower(filepath.Base(path))
	switch {
	case strings.Contains(base, "zsh"):
		return "zsh"
	case strings.Contains(base, "bash"):
		return "bash"
	default:
		return "history"
	}
}

func readCmdShellHistory(paths []string) []models.CatalogItem {
	items := []models.CatalogItem{}
	at := map[string]int{}
	seenPath := map[string]bool{}
	add := func(entry cmdHistoryEntry, kind string, mtime time.Time) {
		when := entry.at
		if when.IsZero() {
			// A bash history without HISTTIMEFORMAT carries no per-command
			// time. The file's mtime is the closest honest answer.
			when = mtime
		}
		if idx, ok := at[entry.command]; ok {
			if when.After(cmdParseTime(items[idx].LastUsed)) {
				items[idx].LastUsed = when.Format(time.RFC3339)
			}
			return
		}
		if len(items) >= cmdtypes.HistoryLimit {
			return
		}
		at[entry.command] = len(items)
		item := models.CatalogItem{Command: entry.command, Source: "history", Detail: kind}
		if !when.IsZero() {
			item.LastUsed = when.Format(time.RFC3339)
		}
		items = append(items, item)
	}
	for _, path := range paths {
		if path == "" || seenPath[path] {
			continue
		}
		seenPath[path] = true
		data, err := readHistFileTail(path)
		if err != nil {
			continue
		}
		info, _ := os.Stat(path)
		mtime := time.Time{}
		if info != nil {
			mtime = info.ModTime()
		}
		kind := historyKind(path)
		for _, entry := range parseShellHistory(data) {
			add(entry, kind, mtime)
		}
	}
	return items
}

func readHistFileTail(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil, err
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	size := info.Size()
	if size > cmdtypes.HistoryReadMax {
		if _, err := f.Seek(size-cmdtypes.HistoryReadMax, io.SeekStart); err != nil {
			return nil, err
		}
	}
	data, err := io.ReadAll(io.LimitReader(f, cmdtypes.HistoryReadMax+1))
	if err != nil {
		return nil, err
	}
	if size > cmdtypes.HistoryReadMax {
		if i := bytes.IndexByte(data, '\n'); i >= 0 {
			data = data[i+1:]
		}
	}
	return data, nil
}

// cmdHistoryEntry is one command line from a shell history file. at is zero
// when the file carries no timestamp for it.
type cmdHistoryEntry struct {
	command string
	at      time.Time
}

// parseShellHistory returns unique commands, newest first, with the time the
// file recorded for each. It understands bash's `#<unix>` timestamp lines and
// zsh's `: ts:0;command` extended format.
func parseShellHistory(data []byte) []cmdHistoryEntry {
	text := zshUnmeta(string(data))
	raw := make([]cmdHistoryEntry, 0, 64)
	skipping := false
	var pending time.Time
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimRight(line, "\r")
		if skipping {
			skipping = strings.HasSuffix(strings.TrimRight(line, " \t"), "\\")
			continue
		}
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "#") {
			if ts, err := strconv.ParseInt(strings.TrimPrefix(line, "#"), 10, 64); err == nil && ts > 0 {
				pending = time.Unix(ts, 0)
				continue
			}
		}
		command := line
		at := pending
		pending = time.Time{}
		if strings.HasPrefix(line, ": ") {
			if semi := strings.IndexByte(line, ';'); semi >= 0 {
				meta := strings.TrimSpace(strings.TrimPrefix(line[:semi], ": "))
				if secs := strings.SplitN(meta, ":", 2); len(secs) > 0 {
					if ts, err := strconv.ParseInt(strings.TrimSpace(secs[0]), 10, 64); err == nil && ts > 0 {
						at = time.Unix(ts, 0)
					}
				}
				command = line[semi+1:]
			}
		}
		command = strings.TrimSpace(command)
		if command == "" || strings.HasPrefix(command, "#") {
			continue
		}
		if strings.HasSuffix(command, "\\") {
			skipping = true
			continue
		}
		raw = append(raw, cmdHistoryEntry{command: command, at: at})
	}
	seen := map[string]bool{}
	out := make([]cmdHistoryEntry, 0, len(raw))
	for i := len(raw) - 1; i >= 0; i-- {
		entry := raw[i]
		if seen[entry.command] {
			continue
		}
		seen[entry.command] = true
		out = append(out, entry)
	}
	return out
}

// cmdParseTime reads a timestamp field; a missing or malformed one is zero.
func cmdParseTime(raw string) time.Time {
	if strings.TrimSpace(raw) == "" {
		return time.Time{}
	}
	at, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return time.Time{}
	}
	return at
}

func zshUnmeta(s string) string {
	if !strings.Contains(s, "\x83") {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == 0x83 && i+1 < len(s) {
			b.WriteByte(s[i+1] ^ 0x20)
			i++
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}
