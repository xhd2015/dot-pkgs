package gitp2p

import (
	"os/exec"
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
