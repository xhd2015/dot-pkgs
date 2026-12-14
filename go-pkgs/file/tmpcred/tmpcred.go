// Package tmpcred installs short-lived credential files for a single request
// and guarantees they are removed again: after the command, on client
// disconnect, on panic, and - if the process dies - on the next recovery.
//
// The package is transport agnostic: callers hand it plaintext bytes (already
// carrying the target path) and get back an Entry that must be passed to
// Remove once the work is done. Nothing here talks HTTP.
//
// COMPATIBILITY CONTRACT - do not change without bumping the version:
//   - Prefix: the obfuscation envelope must stay "X-CRED:v1:" and the key must
//     never change, otherwise clients and servers built against an older
//     version cannot talk to each other.
//   - DigestScheme: how FileEntry.SHA256 is computed (trimmed content).
//   - The journal file name/schema, so an upgrade still recovers leftovers
//     written by a previous process.
package tmpcred

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Prefix marks an obfuscated credential payload. Obfuscation is NOT
// encryption: it only keeps the secret unreadable when the bytes end up in a
// log line, a proxy trace or a packet dump.
const Prefix = "X-CRED:v1:"

// DigestScheme records how FileEntry.SHA256 was computed so a future change of
// the normalization rule cannot silently misread existing journal entries.
const DigestScheme = "sha256-trimspace-v1"

// OnlyMode is the only file mode accepted for a credential target.
const OnlyMode = "0600"

// DefaultMaxFileSize caps a single credential file. Credentials are small by
// nature; the cap keeps the API from becoming a general-purpose file writer.
const DefaultMaxFileSize = 256 * 1024

// JournalName is the journal file inside Options.Dir.
const JournalName = "journal.json"

var xorKey = []byte("ai-critic-tmp-cred-v1-obfuscation")

// File is one credential requested by a single call.
type File struct {
	// Path is the target path: absolute, "~/..." or relative to the target
	// user's home directory (resolved by the store).
	Path string `json:"path"`
	// Data is the obfuscated payload (see Obfuscate).
	Data string `json:"data"`
	// Mode is optional and may only be "0600".
	Mode string `json:"mode,omitempty"`
}

// FileEntry is the journal record of one installed file.
type FileEntry struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// Entry is one install batch: what a single call created.
type Entry struct {
	ID        string      `json:"id"`
	PID       int         `json:"pid"`
	User      string      `json:"user"`
	CreatedAt string      `json:"created_at"`
	Digest    string      `json:"digest"`
	Files     []FileEntry `json:"files"`
	// Dirs lists directories this call created, deepest last. They are removed
	// again (only when empty) after the files are gone.
	Dirs []string `json:"dirs,omitempty"`
}

// Journal is the on-disk record used to clean up after a crash.
type Journal struct {
	Entries []Entry `json:"entries"`
}

// ConflictError reports a target path that already exists. Nothing is written
// when this is returned.
type ConflictError struct{ Path string }

func (e *ConflictError) Error() string {
	return "tmp credential target already exists: " + e.Path
}

// Options configures a Store.
type Options struct {
	// Dir is the state directory (journal + bookkeeping). Required.
	Dir string
	// Warnf receives non-fatal warnings; nil writes "warning: ..." to stderr.
	Warnf func(format string, args ...any)
	// MaxFileSize overrides DefaultMaxFileSize when > 0.
	MaxFileSize int
}

// Store owns one state directory and serializes installs/removals.
type Store struct {
	dir         string
	journalPath string
	warnf       func(format string, args ...any)
	maxFileSize int
	mu          sync.Mutex
}

// New returns a Store bound to opts.Dir.
func New(opts Options) *Store {
	warnf := opts.Warnf
	if warnf == nil {
		warnf = func(format string, args ...any) {
			fmt.Fprintf(os.Stderr, "warning: "+format+"\n", args...)
		}
	}
	max := opts.MaxFileSize
	if max <= 0 {
		max = DefaultMaxFileSize
	}
	return &Store{
		dir:         opts.Dir,
		journalPath: filepath.Join(opts.Dir, JournalName),
		warnf:       warnf,
		maxFileSize: max,
	}
}

// Dir reports the state directory (useful for diagnostics).
func (s *Store) Dir() string { return s.dir }

// Obfuscate encodes credential bytes for transport.
func Obfuscate(plain []byte) string {
	buf := make([]byte, len(plain))
	for i := range plain {
		buf[i] = plain[i] ^ xorKey[i%len(xorKey)]
	}
	return Prefix + base64.StdEncoding.EncodeToString(buf)
}

// Decode reverses Obfuscate.
func Decode(data string) ([]byte, error) {
	if !strings.HasPrefix(data, Prefix) {
		return nil, fmt.Errorf("tmp credential payload is not %q encoded", Prefix)
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(data, Prefix))
	if err != nil {
		return nil, fmt.Errorf("decode tmp credential payload: %w", err)
	}
	out := make([]byte, len(raw))
	for i := range raw {
		out[i] = raw[i] ^ xorKey[i%len(xorKey)]
	}
	return out, nil
}

// normalizedDigest hashes content with leading/trailing whitespace removed, so
// a trailing newline or CRLF difference does not look like a foreign file.
func normalizedDigest(b []byte) string {
	sum := sha256.Sum256(bytes.TrimSpace(b))
	return hex.EncodeToString(sum[:])
}

func newID() string {
	var b [3]byte
	_, _ = rand.Read(b[:])
	return "tcred-" + time.Now().Format("20060102T150405") + "-" + hex.EncodeToString(b[:])
}

// resolveUser returns the home directory and (when a name was given) the uid
// and gid that installed files must be chowned to. uid/gid are -1 for "no
// chown".
func resolveUser(name string) (home string, uid, gid int, err error) {
	if name == "" {
		if h := strings.TrimSpace(os.Getenv("HOME")); h != "" {
			return h, -1, -1, nil
		}
		u, e := user.Current()
		if e != nil {
			return "", -1, -1, fmt.Errorf("resolve current user: %w", e)
		}
		return u.HomeDir, -1, -1, nil
	}
	u, e := user.Lookup(name)
	if e != nil {
		return "", -1, -1, fmt.Errorf("tmp credential user %q: %w", name, e)
	}
	uid, e = strconv.Atoi(u.Uid)
	if e != nil {
		return "", -1, -1, fmt.Errorf("tmp credential user %q: bad uid %q", name, u.Uid)
	}
	gid, e = strconv.Atoi(u.Gid)
	if e != nil {
		return "", -1, -1, fmt.Errorf("tmp credential user %q: bad gid %q", name, u.Gid)
	}
	return u.HomeDir, uid, gid, nil
}

// resolvePath expands ~ and relative paths against home.
func resolvePath(home, raw string) (string, error) {
	p := strings.TrimSpace(raw)
	if p == "" {
		return "", errors.New("tmp credential path is empty")
	}
	switch {
	case p == "~":
		p = home
	case strings.HasPrefix(p, "~/"):
		p = filepath.Join(home, p[2:])
	case strings.HasPrefix(p, "~"):
		return "", fmt.Errorf("tmp credential path %q: only ~ and ~/ are supported", raw)
	case !filepath.IsAbs(p):
		p = filepath.Join(home, p)
	}
	p = filepath.Clean(p)
	if !filepath.IsAbs(p) {
		return "", fmt.Errorf("tmp credential path %q does not resolve to an absolute path", raw)
	}
	return p, nil
}

func (s *Store) ensureDir() error {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return fmt.Errorf("create tmp credential dir: %w", err)
	}
	// MkdirAll leaves an existing dir alone; make sure ours is private.
	_ = os.Chmod(s.dir, 0o700)
	return nil
}

// loadJournal reads the journal; a missing file is an empty journal.
func (s *Store) loadJournal() (*Journal, error) {
	b, err := os.ReadFile(s.journalPath)
	if err != nil {
		if os.IsNotExist(err) {
			return &Journal{}, nil
		}
		return nil, fmt.Errorf("read tmp credential journal: %w", err)
	}
	var j Journal
	if err := json.Unmarshal(b, &j); err != nil {
		return nil, fmt.Errorf("parse tmp credential journal: %w", err)
	}
	return &j, nil
}

// saveJournal writes the journal atomically (temp + rename) with 0600.
func (s *Store) saveJournal(j *Journal) error {
	if err := s.ensureDir(); err != nil {
		return err
	}
	b, err := json.MarshalIndent(j, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	f, err := os.CreateTemp(s.dir, "journal-*.tmp")
	if err != nil {
		return fmt.Errorf("write tmp credential journal: %w", err)
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err := f.Write(b); err != nil {
		_ = f.Close()
		return fmt.Errorf("write tmp credential journal: %w", err)
	}
	if err := f.Chmod(0o600); err != nil {
		_ = f.Close()
		return fmt.Errorf("chmod tmp credential journal: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("close tmp credential journal: %w", err)
	}
	if err := os.Rename(tmp, s.journalPath); err != nil {
		return fmt.Errorf("rename tmp credential journal: %w", err)
	}
	return nil
}

type pendingFile struct {
	path  string
	data  []byte
	entry FileEntry
}

// Install validates every target (no writes yet), records the journal entry and
// only then creates the files with O_EXCL. Any failure rolls everything back.
func (s *Store) Install(userName string, files []File) ([]Entry, error) {
	if len(files) == 0 {
		return nil, nil
	}
	home, uid, gid, err := resolveUser(userName)
	if err != nil {
		return nil, err
	}
	if err := s.ensureDir(); err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	seen := make(map[string]bool, len(files))
	todo := make([]pendingFile, 0, len(files))
	for _, f := range files {
		plain, derr := Decode(f.Data)
		if derr != nil {
			return nil, derr
		}
		if len(plain) > s.maxFileSize {
			return nil, fmt.Errorf("tmp credential %q: %d bytes exceeds the %d byte limit", f.Path, len(plain), s.maxFileSize)
		}
		if f.Mode != "" && f.Mode != OnlyMode {
			return nil, fmt.Errorf("tmp credential %q: only mode %s is supported (got %q)", f.Path, OnlyMode, f.Mode)
		}
		p, perr := resolvePath(home, f.Path)
		if perr != nil {
			return nil, perr
		}
		if seen[p] {
			return nil, fmt.Errorf("tmp credential %q: duplicate target", p)
		}
		seen[p] = true
		if _, serr := os.Lstat(p); serr == nil {
			return nil, &ConflictError{Path: p}
		} else if !os.IsNotExist(serr) {
			return nil, fmt.Errorf("tmp credential %q: %w", p, serr)
		}
		todo = append(todo, pendingFile{
			path: p,
			data: plain,
			entry: FileEntry{
				Path:   p,
				Size:   int64(len(plain)),
				SHA256: normalizedDigest(plain),
			},
		})
	}

	// Directories that will be created (and chowned) on the way to the
	// targets, deepest first, so a later cleanup can remove the empty ones.
	dirs := make([]string, 0, len(todo))
	seenDir := make(map[string]bool, len(todo))
	for _, t := range todo {
		for _, d := range missingDirs(filepath.Dir(t.path)) {
			if !seenDir[d] {
				seenDir[d] = true
				dirs = append(dirs, d)
			}
		}
	}

	entry := Entry{
		ID:        newID(),
		PID:       os.Getpid(),
		User:      userName,
		CreatedAt: time.Now().Format(time.RFC3339),
		Digest:    DigestScheme,
		Dirs:      dirs,
	}
	for _, t := range todo {
		entry.Files = append(entry.Files, t.entry)
	}

	// Journal first: a crash between journal and files leaves a recoverable
	// record, never an untracked file.
	j, err := s.loadJournal()
	if err != nil {
		return nil, err
	}
	j.Entries = append(j.Entries, entry)
	if err := s.saveJournal(j); err != nil {
		return nil, err
	}

	written := make([]string, 0, len(todo))
	abort := func(cause error) ([]Entry, error) {
		for _, p := range written {
			_ = os.Remove(p)
		}
		if jj, lerr := s.loadJournal(); lerr == nil {
			dropEntry(jj, entry.ID)
			_ = s.saveJournal(jj)
		}
		return nil, cause
	}

	for _, t := range todo {
		if err := mkdirAllOwned(filepath.Dir(t.path), uid, gid); err != nil {
			return abort(fmt.Errorf("tmp credential %q: %w", t.path, err))
		}
		fh, err := os.OpenFile(t.path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			if os.IsExist(err) {
				return abort(&ConflictError{Path: t.path})
			}
			return abort(fmt.Errorf("tmp credential %q: %w", t.path, err))
		}
		if _, err := fh.Write(t.data); err != nil {
			_ = fh.Close()
			return abort(fmt.Errorf("tmp credential %q: %w", t.path, err))
		}
		if err := fh.Close(); err != nil {
			return abort(fmt.Errorf("tmp credential %q: %w", t.path, err))
		}
		if uid >= 0 {
			if err := os.Chown(t.path, uid, gid); err != nil {
				return abort(fmt.Errorf("tmp credential %q: chown %d:%d: %w", t.path, uid, gid, err))
			}
		}
		written = append(written, t.path)
	}
	return []Entry{entry}, nil
}

// Remove deletes the files of the given entries. A digest mismatch is only a
// warning: the file is removed anyway. Entries whose files could not be
// removed stay in the journal so the next recovery retries them.
func (s *Store) Remove(entries []Entry) {
	if len(entries) == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	done := make(map[string]bool, len(entries))
	for _, e := range entries {
		if s.cleanupEntry(e) {
			done[e.ID] = true
		}
	}
	if len(done) == 0 {
		return
	}
	j, err := s.loadJournal()
	if err != nil {
		s.warnf("tmp-credential journal read failed: %v", err)
		return
	}
	for id := range done {
		dropEntry(j, id)
	}
	if err := s.saveJournal(j); err != nil {
		s.warnf("tmp-credential journal update failed: %v", err)
	}
}

// RecoverStale removes leftovers recorded by a previous process. It runs once
// at startup, before any request is served.
func (s *Store) RecoverStale() error {
	if err := s.ensureDir(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	j, err := s.loadJournal()
	if err != nil {
		return err
	}
	if len(j.Entries) == 0 {
		return nil
	}
	var keep []Entry
	for _, e := range j.Entries {
		if !s.cleanupEntry(e) {
			keep = append(keep, e)
		}
	}
	j.Entries = keep
	return s.saveJournal(j)
}

func dropEntry(j *Journal, id string) {
	out := j.Entries[:0]
	for _, e := range j.Entries {
		if e.ID != id {
			out = append(out, e)
		}
	}
	j.Entries = out
}

// cleanupEntry removes every file of one entry and then the directories the
// entry created (only if empty); it reports whether everything is gone.
func (s *Store) cleanupEntry(e Entry) bool {
	all := true
	for _, f := range e.Files {
		if err := s.removeOne(f); err != nil {
			all = false
			s.warnf("tmp-credential cleanup %s: %v", f.Path, err)
		}
	}
	// Deepest first: a nested dir cannot be removed before its children.
	for i := len(e.Dirs) - 1; i >= 0; i-- {
		d := e.Dirs[i]
		if err := os.Remove(d); err != nil && !os.IsNotExist(err) {
			if !isNotEmpty(err) {
				all = false
				s.warnf("tmp-credential cleanup dir %s: %v", d, err)
			}
		}
	}
	return all
}

func (s *Store) removeOne(f FileEntry) error {
	b, err := os.ReadFile(f.Path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if got := normalizedDigest(b); got != f.SHA256 {
		s.warnf("tmp-credential content changed at %s (sha256 mismatch; removing anyway)", f.Path)
	}
	if err := os.Remove(f.Path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// missingDirs returns the ancestors of dir that do not exist yet, deepest
// first, stopping at the first existing ancestor.
func missingDirs(dir string) []string {
	var out []string
	for p := dir; ; {
		if _, err := os.Stat(p); err == nil {
			return out
		}
		out = append(out, p)
		parent := filepath.Dir(p)
		if parent == p {
			return out
		}
		p = parent
	}
}

// mkdirAllOwned creates dir (mode 0700) and hands ownership of every directory
// it creates to the target user, so the command can traverse it.
func mkdirAllOwned(dir string, uid, gid int) error {
	missing := missingDirs(dir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if uid < 0 {
		return nil
	}
	for _, d := range missing {
		if err := os.Chown(d, uid, gid); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

func isNotEmpty(err error) bool {
	return strings.Contains(err.Error(), "not empty") ||
		strings.Contains(err.Error(), "directory not empty")
}
