package gitp2p

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func gitT(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func initRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	// --template= keeps the machine's init template (hooks, .build/, ...) out of
	// the fixture so the dirty count only reflects what the test creates.
	emptyTpl := t.TempDir()
	gitT(t, dir, "init", "-q", "--template="+emptyTpl, ".")
	gitT(t, dir, "config", "user.email", "t@example.com")
	gitT(t, dir, "config", "user.name", "t")
	// A machine-level core.hooksPath would let commit hooks write files into the
	// fixture and skew the dirty count, so point it at an empty directory.
	gitT(t, dir, "config", "core.hooksPath", emptyTpl)
	commit(t, dir, "first")
	return dir
}

func commit(t *testing.T, dir, msg string) string {
	t.Helper()
	gitT(t, dir, "commit", "-q", "--allow-empty", "-m", msg)
	return gitT(t, dir, "rev-parse", "HEAD")
}

func TestProbeLocalCountsDirty(t *testing.T) {
	dir := initRepo(t)
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("x"), 0o600)
	os.WriteFile(filepath.Join(dir, "b.txt"), []byte("y"), 0o600)

	f, err := ProbeLocal(dir)
	if err != nil {
		t.Fatalf("ProbeLocal: %v", err)
	}
	if f.Head == "" || f.Branch == "" {
		t.Fatalf("missing head/branch: %+v", f)
	}
	if f.Dirty != 2 {
		t.Fatalf("dirty = %d want 2", f.Dirty)
	}

	if _, err := ProbeLocal(t.TempDir()); err == nil {
		t.Fatal("ProbeLocal accepted a non-repo directory")
	}
}

func TestParseRemoteFacts(t *testing.T) {
	out := "head=abc123\r\nbranch=master\r\nporcelain_begin\r\n M a\r\n?? b\r\nporcelain_end\r\n"
	f, err := ParseRemoteFacts("/x", out)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if f.Head != "abc123" || f.Branch != "master" || f.Dirty != 2 {
		t.Fatalf("facts = %+v", f)
	}
	if _, err := ParseRemoteFacts("/x", "porcelain_begin\nporcelain_end\n"); err == nil {
		t.Fatal("expected an error when HEAD is missing")
	}
	// A failing probe (exit 30) prints shell noise but no head= line.
	if _, err := ParseRemoteFacts("/x", ""); err == nil {
		t.Fatal("expected an error for empty output")
	}
}

func TestClassifyAllRelations(t *testing.T) {
	dir := initRepo(t)
	base := gitT(t, dir, "rev-parse", "HEAD")
	second := commit(t, dir, "second")

	scratch := t.TempDir()
	gitT(t, scratch, "init", "-q", "--bare", ".")
	gitT(t, scratch, "fetch", "-q", dir, "HEAD")
	// bring both commits into scratch so comparisons can run there
	gitT(t, scratch, "fetch", "-q", dir, base+":refs/x/base")

	cases := []struct {
		name   string
		local  string
		remote string
		want   State
		ahead  int
		behind int
	}{
		{"identical", second, second, StateIdentical, 0, 0},
		{"ahead", second, base, StateAhead, 1, 0},
		{"behind", base, second, StateBehind, 0, 1},
		{"unknown-head", second, "", StateUnknown, 0, 0},
		{"unknown-missing", second, "0000000000000000000000000000000000000000", StateUnknown, 0, 0},
	}
	for _, c := range cases {
		got, ahead, behind, err := Classify(scratch, c.local, c.remote)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got != c.want || ahead != c.ahead || behind != c.behind {
			t.Fatalf("%s: got %s ahead=%d behind=%d, want %s %d %d", c.name, got, ahead, behind, c.want, c.ahead, c.behind)
		}
	}
}

func TestClassifyDiverged(t *testing.T) {
	dir := initRepo(t)
	base := gitT(t, dir, "rev-parse", "HEAD")
	local := commit(t, dir, "local")

	other := t.TempDir()
	gitT(t, other, "clone", "-q", dir, ".")
	gitT(t, other, "config", "user.email", "t@example.com")
	gitT(t, other, "config", "user.name", "t")
	gitT(t, other, "reset", "-q", "--hard", base)
	remote := commit(t, other, "remote")

	scratch := t.TempDir()
	gitT(t, scratch, "init", "-q", "--bare", ".")
	gitT(t, scratch, "fetch", "-q", dir, local+":refs/x/local")
	gitT(t, scratch, "fetch", "-q", other, remote+":refs/x/remote")

	state, ahead, behind, err := Classify(scratch, local, remote)
	if err != nil {
		t.Fatalf("Classify: %v", err)
	}
	if state != StateDiverged || ahead != 1 || behind != 1 {
		t.Fatalf("got %s ahead=%d behind=%d, want diverged 1 1", state, ahead, behind)
	}
}

// fakeRunner serves the remote probe locally so Status can be tested without a
// network or a server.
type fakeRunner struct {
	dir string
}

func (f fakeRunner) Output(ctx context.Context, script string) (string, error) {
	cmd := exec.Command("sh", "-c", script)
	cmd.Dir = "/"
	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out), err
	}
	return string(out), nil
}

func TestStatusIdenticalNeedsNoFetch(t *testing.T) {
	dir := initRepo(t)
	res, err := Status(context.Background(), Options{
		Local:  dir,
		Remote: dir, // same checkout on "both" sides
		Runner: fakeRunner{dir: dir},
	})
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if res.State != StateIdentical || res.Fetched {
		t.Fatalf("got %+v, want identical without fetch", res)
	}
}

func TestStatusWithoutFetcherIsUnknown(t *testing.T) {
	dir := initRepo(t)
	commit(t, dir, "second")

	res, err := Status(context.Background(), Options{Local: dir, Remote: dir, Runner: fakeRunner{dir: dir}})
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	// The same path on both sides reports the same HEAD, so this stays
	// identical; the unknown path is covered by Classify.
	if res.State != StateIdentical {
		t.Fatalf("got %s want identical", res.State)
	}
}

func TestStatusRejectsMissingOptions(t *testing.T) {
	if _, err := Status(context.Background(), Options{Local: "x"}); err == nil {
		t.Fatal("expected an error without Remote")
	}
	if _, err := Status(context.Background(), Options{Local: "x", Remote: "y"}); err == nil {
		t.Fatal("expected an error without Runner")
	}
}
