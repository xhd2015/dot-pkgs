# Scenario

**Feature**: shared fixture — a diverged branch rebased in a linked worktree

```
# every leaf: base carries the optional resolver; feature and main both rewrite
# REVISION.txt, so rebasing the worktree must conflict.
init main -> commit base (+ on-conflict resolver, when the leaf configures one)
          -> branch feature (conflicting commit)
          -> main gains its own commit -> linked worktree on feature
          -> Run({"rebase","main"}) -> Response
```

## Preconditions

- `git` on PATH (`go` too, for the Go-resolver leaf; it skips without it).
- Package `github.com/xhd2015/dot-pkgs/go-pkgs/git/rebasehook` importable.
- Hermetic: every git command and the driver run with a git config that ignores
  the operator's global/system config, so no host hook or alias can interfere.

## Steps

1. Root allocates `WorkRoot` under `t.TempDir()`.
2. Each leaf sets `req.Fixture` and calls `buildDiverged`, which lays down the
   base commit — including the resolver form the leaf selected — then the two
   conflicting commits and the linked worktree.
3. Leaves that need a different shape (`multi-commit`, `break-pauses`) add to the
   fixture after `buildDiverged`.
4. `Run` rebases the worktree onto `main` and classifies the outcome.

## Context

- Module: `github.com/xhd2015/dot-pkgs/go-pkgs`
- The conflicting file is `REVISION.txt` — the real case this feature exists
  for: a generated stamp whose value both sides rewrite, so no merge of the two
  values has a meaning.
- The resolver is committed on the **base** commit, not on top of the branch: a
  resolver that only appears in a later commit is not on disk while the rebase
  replays an earlier one, and a real repository's hook is old history anyway.
- Every resolver form writes a marker under
  `script/git/hooks/rebase/on-conflict/markers/`, so a leaf proves *which* form
  ran without trusting the driver's own reporting.
- Fixture repositories carry a `go.mod` so the Go form (`go build
  ./script/git/hooks/rebase/on-conflict`) builds the way it would in a real
  repository.
- Rebasing happens in a linked worktree because that is where both callers
  (wrk land, eluc Code tab) actually rebase.

```go
import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xhd2015/doctest/session"
)

// isolatedGitEnv keeps host git configuration out of every fixture: the
// developer's global hooks must not run against fixture commits.
func isolatedGitEnv() []string {
	return []string{
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_CONFIG_SYSTEM=/dev/null",
		"GIT_TERMINAL_PROMPT=0",
	}
}

// hookDir is the resolver directory, relative to a repository root.
const hookDir = "script/git/hooks/rebase/on-conflict"

// markerDir holds one marker per resolver form that ran.
const markerDir = hookDir + "/markers"

func gitEnv() []string { return append(os.Environ(), isolatedGitEnv()...) }

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = gitEnv()
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v in %s: %v\n%s", args, dir, err, out)
	}
	return strings.TrimSpace(string(out))
}

func buildFixtureResolver(t *testing.T, repo string) {
	t.Helper()
	cmd := exec.Command("go", "build", "-o", filepath.Join(t.TempDir(), "on-conflict"), "./script/git/hooks/rebase/on-conflict")
	cmd.Dir = repo
	cmd.Env = gitEnv()
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("fixture resolver does not build: %v\n%s", err, out)
	}
}

func writeFile(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}

// resolveScript builds one shell resolver form. It finds the repository root
// with Git (a resolver never assumes its own position), drops a marker naming
// the form, then applies its body.
func resolveScript(marker, body string) string {
	return `#!/usr/bin/env bash
set -euo pipefail
root=$(git rev-parse --show-toplevel)
mkdir -p "$root/` + markerDir + `"
touch "$root/` + markerDir + `/` + marker + `"
` + body
}

// shellBody keeps the base commit's own stamp — the value a generated revision
// file must have.
const shellBody = `printf '%s+1' "$(git rev-parse HEAD)" > "$root/REVISION.txt"
git -C "$root" add -- REVISION.txt
`

const runShBody = shellBody

// goResolverBody is a self-contained Go resolver: a repository that ships one
// must not need this package to build it. The package clause is spliced in from
// a placeholder so this harness file does not look like embedded Go program
// text, and so the body's own format verbs stay intact.
var goResolverBody = strings.ReplaceAll(`PACKAGE_CLAUSE

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	root, err := exec.Command("git", "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return err
	}
	toplevel := strings.TrimSpace(string(root))
	head, err := exec.Command("git", "-C", toplevel, "rev-parse", "HEAD").Output()
	if err != nil {
		return err
	}
	stamp := strings.TrimSpace(string(head)) + "+1"
	conflicted, err := exec.Command("git", "-C", toplevel, "diff", "--name-only", "--diff-filter=U").Output()
	if err != nil {
		return err
	}
	for _, path := range strings.Split(strings.TrimSpace(string(conflicted)), "\n") {
		if path == "" {
			continue
		}
		if err := os.WriteFile(toplevel+"/"+path, []byte(stamp), 0644); err != nil {
			return err
		}
		if out, err := exec.Command("git", "-C", toplevel, "add", "--", path).CombinedOutput(); err != nil {
			return fmt.Errorf("%w: %s", err, out)
		}
	}
	markers := toplevel + "/script/git/hooks/rebase/on-conflict/markers"
	if err := os.MkdirAll(markers, 0755); err != nil {
		return err
	}
	return os.WriteFile(markers+"/go", nil, 0644)
}
`, "PACKAGE_CLAUSE", "package main")

// writeResolver lays down the resolver files for one fixture in repo. It only
// writes; committing is the caller's business.
func writeResolver(t *testing.T, repo string, fixture Fixture) {
	t.Helper()
	dir := filepath.Join(repo, filepath.FromSlash(hookDir))
	switch fixture {
	case ShellHook:
		writeFile(t, dir+".sh", resolveScript("shell", shellBody), 0755)
	case RunShHook:
		writeFile(t, filepath.Join(dir, "run.sh"), resolveScript("run-sh", runShBody), 0755)
	case GoHook, LaterHook:
		writeFile(t, filepath.Join(dir, "main.go"), goResolverBody, 0644)
	case AllHooks:
		writeFile(t, dir+".sh", resolveScript("shell", shellBody), 0755)
		writeFile(t, filepath.Join(dir, "run.sh"), resolveScript("run-sh", runShBody), 0755)
		writeFile(t, filepath.Join(dir, "main.go"), goResolverBody, 0644)
	case GoNotMain:
		writeFile(t, filepath.Join(dir, "helper.go"), "package helper\n", 0644)
	case FailingHook:
		writeFile(t, dir+".sh", resolveScript("fail", "echo 'cannot resolve this' >&2\nexit 1\n"), 0755)
	case NoopHook:
		writeFile(t, dir+".sh", resolveScript("noop", "exit 0\n"), 0755)
	}
}

// buildDiverged builds the fixture the leaf asked for: a repository whose base
// commit carries the resolver, a feature branch in a linked worktree, and main
// moved forward — both sides rewrite REVISION.txt, so the rebase must conflict.
func buildDiverged(t *testing.T, req *Request) {
	t.Helper()
	main := filepath.Join(req.WorkRoot, "main")
	if err := os.MkdirAll(main, 0755); err != nil {
		t.Fatal(err)
	}
	git(t, main, "init", "-b", "main")
	git(t, main, "config", "user.email", "test@test.com")
	git(t, main, "config", "user.name", "Test")
	writeFile(t, filepath.Join(main, "go.mod"), "module fixture\n\ngo 1.25\n", 0644)
	writeFile(t, filepath.Join(main, "REVISION.txt"), "base", 0644)
	writeFile(t, filepath.Join(main, "common.txt"), "common\n", 0644)
	git(t, main, "add", "-A")
	git(t, main, "commit", "-m", "base")

	switch req.Fixture {
	case NoHook:
		// Nothing to configure.
	case MainOnlyHook:
		// The resolver belongs to the repository, not to this branch: present
		// in the main checkout's files, never committed here.
		writeFile(t, filepath.Join(main, filepath.FromSlash(hookDir))+".sh", resolveScript("main-only", shellBody), 0755)
	case LaterHook:
		// Committed further down, above the conflicting commit.
	default:
		writeResolver(t, main, req.Fixture)
		if req.Fixture == GoHook || req.Fixture == AllHooks {
			buildFixtureResolver(t, main)
		}
		git(t, main, "add", "-A")
		git(t, main, "commit", "-m", "add on-conflict resolver")
	}

	git(t, main, "checkout", "-b", "feature")
	writeFile(t, filepath.Join(main, "REVISION.txt"), "feature", 0644)
	writeFile(t, filepath.Join(main, "feature.txt"), "feature\n", 0644)
	git(t, main, "add", "-A")
	git(t, main, "commit", "-m", "feature")

	if req.Fixture == LaterHook {
		// The resolver arrives *after* the conflicting commit in the replay
		// order: when the rebase rewrites the conflicting commit, git has
		// already checked out a tree without any resolver in it.
		stamp := git(t, main, "rev-parse", "HEAD")
		writeFile(t, filepath.Join(main, "REVISION.txt"), stamp+"+1", 0644)
		git(t, main, "add", "-A")
		git(t, main, "commit", "-m", "bump the stamp")
		writeResolver(t, main, LaterHook)
		buildFixtureResolver(t, main)
		git(t, main, "add", "-A")
		git(t, main, "commit", "-m", "add on-conflict resolver")
	}

	git(t, main, "checkout", "main")
	writeFile(t, filepath.Join(main, "REVISION.txt"), "main", 0644)
	writeFile(t, filepath.Join(main, "main.txt"), "main\n", 0644)
	git(t, main, "add", "-A")
	git(t, main, "commit", "-m", "main")

	worktree := filepath.Join(req.WorkRoot, "feature-wt")
	git(t, main, "worktree", "add", worktree, "feature")

	req.MainRepo = main
	req.Repo = worktree
	req.Args = []string{"rebase", "main"}
}

// markerExists reports whether a resolver form left its run marker.
func markerExists(t *testing.T, repo, name string) bool {
	t.Helper()
	_, err := os.Stat(filepath.Join(repo, filepath.FromSlash(markerDir), name))
	return err == nil
}

// rebaseLeftInProgress reports whether the checkout still has a rebase going.
func rebaseLeftInProgress(t *testing.T, repo string) bool {
	t.Helper()
	gitDir := git(t, repo, "rev-parse", "--absolute-git-dir")
	for _, name := range []string{"rebase-merge", "rebase-apply"} {
		if _, err := os.Stat(filepath.Join(gitDir, name)); err == nil {
			return true
		}
	}
	return false
}

func unmerged(t *testing.T, repo string) []string {
	t.Helper()
	out := git(t, repo, "diff", "--name-only", "--diff-filter=U")
	if out == "" {
		return nil
	}
	return strings.Split(out, "\n")
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func Setup(t *testing.T, d *session.Doctest, req *Request) error {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available on PATH")
	}
	req.WorkRoot = t.TempDir()
	req.Fixture = NoHook
	return nil
}
```
