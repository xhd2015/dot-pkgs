package tmpcred

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func newStore(t *testing.T) (*Store, *warnRecorder) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "state")
	w := &warnRecorder{}
	return New(Options{Dir: dir, Warnf: w.add}), w
}

type warnRecorder struct {
	mu   sync.Mutex
	msgs []string
}

func (w *warnRecorder) add(format string, args ...any) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.msgs = append(w.msgs, strings.TrimSpace(format))
}

func (w *warnRecorder) count() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.msgs)
}

func (w *warnRecorder) all() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]string(nil), w.msgs...)
}

func file(path string, plain string) File {
	return File{Path: path, Data: Obfuscate([]byte(plain)), Mode: OnlyMode}
}

func TestObfuscateGolden(t *testing.T) {
	// The key and envelope are a compatibility contract: clients/servers built
	// against an older release must still interoperate.
	// Golden values: derived from xorKey above and pinned here on purpose.
	cases := map[string]string{
		"abc":      "X-CRED:v1:AAtO",
		"s3cret\n": "X-CRED:v1:ElpOERcdfg==",
	}
	for plain, want := range cases {
		if got := Obfuscate([]byte(plain)); got != want {
			t.Fatalf("obfuscation drifted for %q: got %q want %q (changing the key breaks cross-version interop)", plain, got, want)
		}
	}
	back, err := Decode(Obfuscate([]byte("abc")))
	if err != nil || string(back) != "abc" {
		t.Fatalf("Decode round trip: %q %v", back, err)
	}
	if _, err := Decode("plain"); err == nil {
		t.Fatal("Decode accepted a payload without the envelope prefix")
	}
}

func TestInstallThenRemove(t *testing.T) {
	s, w := newStore(t)
	home := t.TempDir()
	t.Setenv("HOME", home)

	target := filepath.Join(home, "sub", "key")
	entries, err := s.Install("", []File{file(target, "s3cret\n")})
	if err != nil {
		t.Fatalf("Install: %v", err)
	}
	b, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("read installed file: %v", err)
	}
	if string(b) != "s3cret\n" {
		t.Fatalf("content = %q", b)
	}
	st, _ := os.Stat(target)
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v want 0600", st.Mode().Perm())
	}
	if len(entries[0].Dirs) == 0 {
		t.Fatal("expected the created directory to be recorded")
	}

	s.Remove(entries)
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("file still present after Remove: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, "sub")); !os.IsNotExist(err) {
		t.Fatalf("created dir still present after Remove: %v", err)
	}
	j, err := s.loadJournal()
	if err != nil {
		t.Fatal(err)
	}
	if len(j.Entries) != 0 {
		t.Fatalf("journal not empty: %+v", j.Entries)
	}
	if w.count() != 0 {
		t.Fatalf("unexpected warnings: %v", w.all())
	}
}

func TestInstallConflictIsAtomic(t *testing.T) {
	s, _ := newStore(t)
	home := t.TempDir()
	t.Setenv("HOME", home)

	existing := filepath.Join(home, "existing")
	if err := os.WriteFile(existing, []byte("keep me"), 0o600); err != nil {
		t.Fatal(err)
	}
	fresh := filepath.Join(home, "fresh")

	_, err := s.Install("", []File{file(fresh, "x"), file(existing, "y")})
	var conflict *ConflictError
	if !errors.As(err, &conflict) {
		t.Fatalf("want ConflictError, got %v", err)
	}
	if conflict.Path != existing {
		t.Fatalf("conflict path = %q want %q", conflict.Path, existing)
	}
	if _, err := os.Stat(fresh); !os.IsNotExist(err) {
		t.Fatalf("second target was written despite the conflict: %v", err)
	}
	if b, _ := os.ReadFile(existing); string(b) != "keep me" {
		t.Fatalf("existing file was modified: %q", b)
	}
	j, _ := s.loadJournal()
	if len(j.Entries) != 0 {
		t.Fatalf("journal should be empty, got %+v", j.Entries)
	}
}

func TestInstallRejectsUnsafeInput(t *testing.T) {
	s, _ := newStore(t)
	home := t.TempDir()
	t.Setenv("HOME", home)

	cases := []struct {
		name string
		f    File
		want string
	}{
		{"mode", File{Path: filepath.Join(home, "a"), Data: Obfuscate([]byte("x")), Mode: "0644"}, "only mode 0600"},
		{"tilde-user", File{Path: "~root/x", Data: Obfuscate([]byte("x"))}, "only ~ and ~/ are supported"},
		{"empty", File{Path: "  ", Data: Obfuscate([]byte("x"))}, "path is empty"},
		{"raw", File{Path: filepath.Join(home, "b"), Data: "plain"}, "not \"X-CRED:v1:\" encoded"},
	}
	for _, c := range cases {
		_, err := s.Install("", []File{c.f})
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Fatalf("%s: err = %v want substring %q", c.name, err, c.want)
		}
	}

	_, err := s.Install("", []File{file(filepath.Join(home, "big"), strings.Repeat("x", DefaultMaxFileSize+1))})
	if err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("size limit: err = %v", err)
	}
}

func TestRemoveWarnsOnRealChangeButStillDeletes(t *testing.T) {
	s, w := newStore(t)
	home := t.TempDir()
	t.Setenv("HOME", home)

	target := filepath.Join(home, "k")
	entries, err := s.Install("", []File{file(target, "abc")})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("different"), 0o600); err != nil {
		t.Fatal(err)
	}
	s.Remove(entries)
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("mismatched file was not removed: %v", err)
	}
	if w.count() != 1 || !strings.Contains(w.all()[0], "sha256 mismatch") {
		t.Fatalf("want exactly one mismatch warning, got %v", w.all())
	}
}

func TestRemoveIgnoresWhitespaceOnlyChange(t *testing.T) {
	s, w := newStore(t)
	home := t.TempDir()
	t.Setenv("HOME", home)

	target := filepath.Join(home, "k")
	entries, err := s.Install("", []File{file(target, "abc")})
	if err != nil {
		t.Fatal(err)
	}
	// Same content, different trailing whitespace: not a foreign file.
	if err := os.WriteFile(target, []byte("abc\n\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s.Remove(entries)
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("file was not removed: %v", err)
	}
	if w.count() != 0 {
		t.Fatalf("whitespace-only change must not warn, got %v", w.all())
	}
}

func TestRecoverStale(t *testing.T) {
	s, w := newStore(t)
	home := t.TempDir()
	t.Setenv("HOME", home)

	a := filepath.Join(home, "a")
	b := filepath.Join(home, "b")
	if _, err := s.Install("", []File{file(a, "1"), file(b, "2")}); err != nil {
		t.Fatal(err)
	}
	// Simulate a crash: files and journal survive, no Remove runs.
	if err := os.WriteFile(a, []byte("1\n"), 0o600); err != nil { // whitespace-only change
		t.Fatal(err)
	}
	if err := os.WriteFile(b, []byte("tampered"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := s.RecoverStale(); err != nil {
		t.Fatalf("RecoverStale: %v", err)
	}
	for _, p := range []string{a, b} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("%s survived recovery", p)
		}
	}
	j, err := s.loadJournal()
	if err != nil {
		t.Fatal(err)
	}
	if len(j.Entries) != 0 {
		t.Fatalf("journal not cleared: %+v", j.Entries)
	}
	if w.count() != 1 || !strings.Contains(w.all()[0], "sha256 mismatch") {
		t.Fatalf("want only the tampered file to warn, got %v", w.all())
	}
}

func TestRecoverStaleKeepsUnremovableEntry(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can remove files regardless of directory permissions")
	}
	s, _ := newStore(t)
	home := t.TempDir()
	t.Setenv("HOME", home)

	dir := filepath.Join(home, "locked")
	target := filepath.Join(dir, "k")
	entries, err := s.Install("", []File{file(target, "x")})
	if err != nil {
		t.Fatal(err)
	}
	// Make the parent directory unremovable/unreadable so cleanup must fail.
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0o700)

	if err := s.RecoverStale(); err != nil {
		t.Fatalf("RecoverStale: %v", err)
	}
	j, _ := s.loadJournal()
	if len(j.Entries) == 0 {
		t.Fatal("entry with an unremovable file must stay in the journal for the next recovery")
	}
	_ = entries
}

func TestResolvePath(t *testing.T) {
	home := "/home/tester"
	cases := map[string]string{
		"~":            home,
		"~/a/b":        home + "/a/b",
		"rel":          home + "/rel",
		"/abs/path":    "/abs/path",
		"  ~/padded  ": home + "/padded",
	}
	for in, want := range cases {
		got, err := resolvePath(home, in)
		if err != nil || got != want {
			t.Fatalf("resolvePath(%q) = %q, %v want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "~root/x", "~user"} {
		if _, err := resolvePath(home, bad); err == nil {
			t.Fatalf("resolvePath(%q) should fail", bad)
		}
	}
}

func TestJournalIsPrivateAndAtomic(t *testing.T) {
	s, _ := newStore(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	if _, err := s.Install("", []File{file(filepath.Join(home, "k"), "x")}); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(s.journalPath)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("journal mode = %v want 0600", st.Mode().Perm())
	}
	dir, err := os.Stat(s.dir)
	if err != nil {
		t.Fatal(err)
	}
	if dir.Mode().Perm() != 0o700 {
		t.Fatalf("state dir mode = %v want 0700", dir.Mode().Perm())
	}
	entries, _ := os.ReadDir(s.dir)
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tmp") {
			t.Fatalf("temporary journal file leaked: %s", e.Name())
		}
	}
}
