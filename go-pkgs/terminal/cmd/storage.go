package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"sync"

	"github.com/xhd2015/dot-pkgs/go-pkgs/terminal/cmd/models"
	cmdtypes "github.com/xhd2015/dot-pkgs/go-pkgs/terminal/cmd/types"
)

func readJSONFile(path string, dest any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, dest); err != nil {
		return fmt.Errorf("corrupt %s: %w", filepath.Base(path), err)
	}
	return nil
}

func writeJSONFile(path string, v any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp, err := os.CreateTemp(filepath.Dir(path), ".json-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err == nil {
		_, err = tmp.Write(data)
	}
	if err == nil {
		err = tmp.Sync()
	}
	closeErr := tmp.Close()
	if err != nil {
		return fmt.Errorf("write %s: %w", filepath.Base(path), err)
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(tmpName, path)
}

// cmdLogWriter appends to out.log up to LogLimit. Past the limit it keeps
// reporting success without writing, so the child never blocks on a full pipe.
type cmdLogWriter struct {
	mu        sync.Mutex
	file      *os.File
	written   int64
	truncated bool
}

func (w *cmdLogWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	n := len(p)
	room := int64(cmdtypes.LogLimit) - w.written
	if room <= 0 {
		w.truncated = true
		return n, nil
	}
	if int64(len(p)) > room {
		p = p[:room]
		w.truncated = true
	}
	if len(p) == 0 {
		return n, nil
	}
	if _, err := w.file.Write(p); err != nil {
		// A full or broken disk must not stop the run; the log simply ends.
		w.truncated = true
		return n, nil
	}
	w.written += int64(len(p))
	return n, nil
}

func (w *cmdLogWriter) state() (int64, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.written, w.truncated
}

func readCmdMeta(dir, runID string) (models.RunMeta, error) {
	var meta models.RunMeta
	path := filepath.Join(dir, runID, "meta.json")
	if err := readJSONFile(path, &meta); err != nil {
		return models.RunMeta{}, err
	}
	if meta.RunID == "" {
		return models.RunMeta{}, os.ErrNotExist
	}
	return meta, nil
}

// cmdChunk reads from cursor up to the chunk limit. The run's size is read
// before the bytes so a chunk never claims to end past what it delivered.
func cmdChunk(dir string, meta models.RunMeta, cursor int64) (models.RunChunk, error) {
	chunk := models.RunChunk{RunMeta: meta, Cursor: cursor}
	file, err := os.Open(filepath.Join(dir, meta.RunID, "out.log"))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return chunk, nil
		}
		return models.RunChunk{}, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return models.RunChunk{}, err
	}
	chunk.Size = info.Size()
	if cursor < 0 {
		cursor = 0
	}
	if cursor > chunk.Size {
		cursor = chunk.Size
	}
	chunk.Cursor = cursor
	length := chunk.Size - cursor
	if length > cmdtypes.ChunkLimit {
		length = cmdtypes.ChunkLimit
	}
	if length <= 0 {
		return chunk, nil
	}
	buf := make([]byte, length)
	n, err := file.ReadAt(buf, cursor)
	if err != nil && !errors.Is(err, io.EOF) {
		return models.RunChunk{}, err
	}
	chunk.Chunk = string(buf[:n])
	chunk.Cursor = cursor + int64(n)
	return chunk, nil
}

// recentRuns lists the newest runs of one tab, newest first. `tab` empty keeps
// the session-wide view; the tab filter runs before RecentLimit.
func (e *Engine) recentRuns(dir, tab string) []models.CatalogItem {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return []models.CatalogItem{}
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() && cmdtypes.RunIDPattern.MatchString(entry.Name()) {
			names = append(names, entry.Name())
		}
	}
	// Run ids start with a UTC timestamp, so name order is newest first.
	sort.Sort(sort.Reverse(sort.StringSlice(names)))
	if len(names) > cmdtypes.KeepRuns {
		names = names[:cmdtypes.KeepRuns]
	}
	items := make([]models.CatalogItem, 0, cmdtypes.RecentLimit)
	for _, name := range names {
		meta, err := readCmdMeta(dir, name)
		if err != nil || meta.Command == "" || !tabMatches(meta.Tab, tab) {
			continue
		}
		// Adopt before reading the row: a detached run's pid and adopted flag
		// are facts this server learns from the host it found.
		meta = e.adopt(dir, meta)
		items = append(items, models.CatalogItem{
			Command:  meta.Command,
			Source:   "recent",
			RunID:    meta.RunID,
			Status:   e.reportedStatus(meta),
			ExitCode: meta.ExitCode,
			At:       meta.StartedAt,
			Tab:      meta.Tab,
			Lifetime: meta.Lifetime,
			Adopted:  meta.Adopted,
			PID:      meta.PID,
		})
		if len(items) >= cmdtypes.RecentLimit {
			break
		}
	}
	return items
}

// pruneCmdRuns bounds a scope's on-disk history. Running runs and runs still
// held in memory are never removed.
func (e *Engine) pruneCmdRuns(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() && cmdtypes.RunIDPattern.MatchString(entry.Name()) {
			names = append(names, entry.Name())
		}
	}
	if len(names) <= cmdtypes.KeepRuns {
		return
	}
	sort.Sort(sort.Reverse(sort.StringSlice(names)))
	for _, name := range names[cmdtypes.DropRuns:] {
		if e.runByID(name) != nil {
			continue
		}
		_ = os.RemoveAll(filepath.Join(dir, name))
	}
}

// clearRuns removes one tab's runs, leaving the other tabs' transcripts alone.
func (e *Engine) clearRuns(dir, tab string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if !entry.IsDir() || !cmdtypes.RunIDPattern.MatchString(entry.Name()) {
			continue
		}
		if run := e.runByID(entry.Name()); run != nil && run.snapshot().Status == cmdtypes.RunStatusRunning {
			continue
		}
		if !runInTab(dir, entry.Name(), tab) {
			continue
		}
		_ = os.RemoveAll(filepath.Join(dir, entry.Name()))
	}
}

func runInTab(dir, runID, tab string) bool {
	if tab == "" {
		return true
	}
	meta, err := readCmdMeta(dir, runID)
	if err != nil {
		return false
	}
	return tabMatches(meta.Tab, tab)
}
