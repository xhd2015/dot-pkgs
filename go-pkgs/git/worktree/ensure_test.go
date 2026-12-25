package worktree

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestEnsureCreatesThenReuses(t *testing.T) {
	repo := initTempRepo(t, "master")
	target := filepath.Join(t.TempDir(), "wt")

	result, err := Ensure(context.Background(), EnsureOptions{
		Repo: repo, Path: target, Branch: "feature/create",
	})
	if err != nil {
		t.Fatalf("first Ensure: %v", err)
	}
	if result.Outcome != EnsureOutcomeCreated || !result.BranchCreated {
		t.Fatalf("first result = %+v, want created and branchCreated", result)
	}
	if result.Entry.Branch != "feature/create" || !samePath(result.Entry.Path, target) {
		t.Fatalf("entry = %+v", result.Entry)
	}
	head := ensureGit(t, target, "rev-parse", "HEAD")
	if result.Entry.HEAD != head {
		t.Fatalf("entry HEAD = %q, repo HEAD = %q", result.Entry.HEAD, head)
	}

	result, err = Ensure(context.Background(), EnsureOptions{
		Repo: repo, Path: target, Branch: "feature/create",
	})
	if err != nil {
		t.Fatalf("second Ensure: %v", err)
	}
	if result.Outcome != EnsureOutcomeReused || result.BranchCreated {
		t.Fatalf("second result = %+v, want reused and no branchCreated", result)
	}
	if got := ensureGit(t, target, "rev-parse", "HEAD"); got != head {
		t.Fatalf("reuse changed HEAD from %s to %s", head, got)
	}
}

func TestEnsureAttachesExistingBranchAtItsTip(t *testing.T) {
	repo := initTempRepo(t, "master")
	ensureGit(t, repo, "branch", "feature/existing")
	oldTip := ensureGit(t, repo, "rev-parse", "refs/heads/feature/existing")
	if err := os.WriteFile(filepath.Join(repo, "next.txt"), []byte("next\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ensureGit(t, repo, "add", "next.txt")
	ensureGit(t, repo, "commit", "-m", "move master")
	newMaster := ensureGit(t, repo, "rev-parse", "HEAD")
	if oldTip == newMaster {
		t.Fatal("test setup did not move master")
	}

	target := filepath.Join(t.TempDir(), "wt")
	result, err := Ensure(context.Background(), EnsureOptions{
		Repo: repo, Path: target, Branch: "feature/existing", StartPoint: "HEAD",
	})
	if err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	if result.Outcome != EnsureOutcomeAttached || result.BranchCreated {
		t.Fatalf("result = %+v, want attached without creating branch", result)
	}
	if result.Entry.HEAD != oldTip {
		t.Fatalf("attached HEAD = %s, want existing branch tip %s", result.Entry.HEAD, oldTip)
	}
	if got := ensureGit(t, target, "rev-parse", "HEAD"); got != oldTip {
		t.Fatalf("worktree HEAD = %s, want %s", got, oldTip)
	}
}

func TestEnsureCreatesBranchFromStartPoint(t *testing.T) {
	repo := initTempRepo(t, "master")
	first := ensureGit(t, repo, "rev-parse", "HEAD")
	if err := os.WriteFile(filepath.Join(repo, "second.txt"), []byte("second\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ensureGit(t, repo, "add", "second.txt")
	ensureGit(t, repo, "commit", "-m", "second")
	target := filepath.Join(t.TempDir(), "wt")
	result, err := Ensure(context.Background(), EnsureOptions{
		Repo: repo, Path: target, Branch: "feature/from-first", StartPoint: first,
	})
	if err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	if result.Outcome != EnsureOutcomeCreated || !result.BranchCreated {
		t.Fatalf("result = %+v", result)
	}
	if got := ensureGit(t, target, "rev-parse", "HEAD"); got != first {
		t.Fatalf("created HEAD = %s, want %s", got, first)
	}
}

func TestEnsureRejectsConflictingStateWithoutMutation(t *testing.T) {
	t.Run("unregistered path", func(t *testing.T) {
		repo := initTempRepo(t, "master")
		target := filepath.Join(t.TempDir(), "occupied")
		if err := os.MkdirAll(target, 0o755); err != nil {
			t.Fatal(err)
		}
		marker := filepath.Join(target, "keep.txt")
		if err := os.WriteFile(marker, []byte("keep"), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := Ensure(context.Background(), EnsureOptions{Repo: repo, Path: target, Branch: "feature/conflict"})
		var pathErr *PathUnregisteredError
		if !errors.As(err, &pathErr) {
			t.Fatalf("error = %v, want PathUnregisteredError", err)
		}
		if data, err := os.ReadFile(marker); err != nil || string(data) != "keep" {
			t.Fatalf("marker changed: %q %v", data, err)
		}
		if ensureBranchExists(t, repo, "feature/conflict") {
			t.Fatal("conflict created a branch")
		}
	})

	t.Run("path on another branch", func(t *testing.T) {
		repo := initTempRepo(t, "master")
		target := filepath.Join(t.TempDir(), "wt")
		if _, err := Ensure(context.Background(), EnsureOptions{Repo: repo, Path: target, Branch: "first"}); err != nil {
			t.Fatal(err)
		}
		_, err := Ensure(context.Background(), EnsureOptions{Repo: repo, Path: target, Branch: "second"})
		var pathErr *PathRegisteredOnOtherBranchError
		if !errors.As(err, &pathErr) {
			t.Fatalf("error = %v, want PathRegisteredOnOtherBranchError", err)
		}
		if pathErr.ExistingBranch != "first" || pathErr.Branch != "second" {
			t.Fatalf("path error = %+v", pathErr)
		}
		if got := ensureGit(t, target, "branch", "--show-current"); got != "first" {
			t.Fatalf("existing checkout branch changed to %q", got)
		}
		if ensureBranchExists(t, repo, "second") {
			t.Fatal("conflict created the second branch")
		}
	})

	t.Run("branch checked out elsewhere", func(t *testing.T) {
		repo := initTempRepo(t, "master")
		first := filepath.Join(t.TempDir(), "first")
		second := filepath.Join(t.TempDir(), "second")
		if _, err := Ensure(context.Background(), EnsureOptions{Repo: repo, Path: first, Branch: "shared"}); err != nil {
			t.Fatal(err)
		}
		_, err := Ensure(context.Background(), EnsureOptions{Repo: repo, Path: second, Branch: "shared"})
		var checkedOut *BranchCheckedOutElsewhereError
		if !errors.As(err, &checkedOut) {
			t.Fatalf("error = %v, want BranchCheckedOutElsewhereError", err)
		}
		if !samePath(checkedOut.Path, first) {
			t.Fatalf("existing path = %q, want %q", checkedOut.Path, first)
		}
		if _, err := os.Lstat(second); !os.IsNotExist(err) {
			t.Fatalf("second path exists after conflict: %v", err)
		}
	})

	t.Run("strict create reports existing branch or worktree", func(t *testing.T) {
		repo := initTempRepo(t, "master")
		ensureGit(t, repo, "branch", "feature/existing")
		target := filepath.Join(t.TempDir(), "wt")
		_, err := Ensure(context.Background(), EnsureOptions{
			Repo: repo, Path: target, Branch: "feature/existing", Mode: EnsureCreate,
		})
		var branchErr *BranchExistsError
		if !errors.As(err, &branchErr) {
			t.Fatalf("error = %v, want BranchExistsError", err)
		}
		if _, err := os.Lstat(target); !os.IsNotExist(err) {
			t.Fatalf("target exists after strict branch conflict: %v", err)
		}

		if _, err := Ensure(context.Background(), EnsureOptions{
			Repo: repo, Path: target, Branch: "feature/fresh",
		}); err != nil {
			t.Fatal(err)
		}
		_, err = Ensure(context.Background(), EnsureOptions{
			Repo: repo, Path: target, Branch: "feature/fresh", Mode: EnsureCreate,
		})
		var existsErr *WorktreeExistsError
		if !errors.As(err, &existsErr) {
			t.Fatalf("error = %v, want WorktreeExistsError", err)
		}
	})

	t.Run("main checkout path", func(t *testing.T) {
		repo := initTempRepo(t, "master")
		_, err := Ensure(context.Background(), EnsureOptions{Repo: repo, Path: repo, Branch: "master"})
		var mainErr *PathIsMainCheckoutError
		if !errors.As(err, &mainErr) {
			t.Fatalf("error = %v, want PathIsMainCheckoutError", err)
		}
	})

	t.Run("invalid start point creates nothing", func(t *testing.T) {
		repo := initTempRepo(t, "master")
		target := filepath.Join(t.TempDir(), "wt")
		_, err := Ensure(context.Background(), EnsureOptions{
			Repo: repo, Path: target, Branch: "feature/bad-start", StartPoint: "does-not-exist",
		})
		if err == nil {
			t.Fatal("expected invalid start point error")
		}
		if ensureBranchExists(t, repo, "feature/bad-start") {
			t.Fatal("invalid start point created a branch")
		}
		if _, err := os.Lstat(target); !os.IsNotExist(err) {
			t.Fatalf("invalid start point created a path: %v", err)
		}
	})
}

func TestEnsureDeadWorktreeIsReportedNotRecreated(t *testing.T) {
	repo := initTempRepo(t, "master")
	target := filepath.Join(t.TempDir(), "wt")
	if _, err := Ensure(context.Background(), EnsureOptions{Repo: repo, Path: target, Branch: "feature/dead"}); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(target); err != nil {
		t.Fatal(err)
	}
	_, err := Ensure(context.Background(), EnsureOptions{Repo: repo, Path: target, Branch: "feature/dead"})
	var deadErr *WorktreeDeadError
	if !errors.As(err, &deadErr) {
		t.Fatalf("error = %v, want WorktreeDeadError", err)
	}
	if _, err := os.Lstat(target); !os.IsNotExist(err) {
		t.Fatalf("dead worktree was recreated: %v", err)
	}
}

func TestEnsureSerializesConcurrentCallers(t *testing.T) {
	repo := initTempRepo(t, "master")
	target := filepath.Join(t.TempDir(), "wt")
	const callers = 8
	start := make(chan struct{})
	results := make([]EnsureResult, callers)
	errs := make([]error, callers)
	var wg sync.WaitGroup
	for i := 0; i < callers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			results[i], errs[i] = Ensure(context.Background(), EnsureOptions{
				Repo: repo, Path: target, Branch: "feature/concurrent",
			})
		}(i)
	}
	close(start)
	wg.Wait()
	created := 0
	for i := 0; i < callers; i++ {
		if errs[i] != nil {
			t.Fatalf("caller %d: %v", i, errs[i])
		}
		if results[i].Outcome == EnsureOutcomeCreated {
			created++
		}
		if results[i].Outcome != EnsureOutcomeCreated && results[i].Outcome != EnsureOutcomeReused {
			t.Fatalf("caller %d outcome = %q", i, results[i].Outcome)
		}
	}
	if created != 1 {
		t.Fatalf("created count = %d, want 1", created)
	}
	if got := ensureGit(t, target, "branch", "--show-current"); got != "feature/concurrent" {
		t.Fatalf("branch = %q", got)
	}
}

func TestEnsureSerializesDifferentPathsForSameBranch(t *testing.T) {
	repo := initTempRepo(t, "master")
	target := filepath.Join(t.TempDir(), "wt")
	start := make(chan struct{})
	results := make([]EnsureResult, 2)
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			results[i], errs[i] = Ensure(context.Background(), EnsureOptions{
				Repo: repo, Path: target + fmt.Sprintf("-%d", i), Branch: "feature/shared-path",
			})
		}(i)
	}
	close(start)
	wg.Wait()
	created, conflicts := 0, 0
	for i := 0; i < 2; i++ {
		if errs[i] == nil {
			if results[i].Outcome == EnsureOutcomeCreated {
				created++
			}
			continue
		}
		var checkedOut *BranchCheckedOutElsewhereError
		if errors.As(errs[i], &checkedOut) {
			conflicts++
			continue
		}
		t.Fatalf("caller %d unexpected error: %v", i, errs[i])
	}
	if created != 1 || conflicts != 1 {
		t.Fatalf("created=%d conflicts=%d, want 1 and 1", created, conflicts)
	}
}

const (
	ensureProcessHelperEnv = "DOT_PKGS_WORKTREE_ENSURE_HELPER"
	ensureProcessRepoEnv   = "DOT_PKGS_WORKTREE_ENSURE_REPO"
	ensureProcessPathEnv   = "DOT_PKGS_WORKTREE_ENSURE_PATH"
	ensureProcessBranchEnv = "DOT_PKGS_WORKTREE_ENSURE_BRANCH"
)

func TestEnsureProcessHelper(t *testing.T) {
	if os.Getenv(ensureProcessHelperEnv) != "1" {
		t.Skip("helper process for TestEnsureSerializesAcrossProcesses")
	}
	_, err := Ensure(context.Background(), EnsureOptions{
		Repo:   os.Getenv(ensureProcessRepoEnv),
		Path:   os.Getenv(ensureProcessPathEnv),
		Branch: os.Getenv(ensureProcessBranchEnv),
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestEnsureSerializesAcrossProcesses(t *testing.T) {
	repo := initTempRepo(t, "master")
	target := filepath.Join(t.TempDir(), "wt")
	const branch = "feature/process"

	run := func() error {
		cmd := exec.Command(os.Args[0], "-test.run=^TestEnsureProcessHelper$")
		cmd.Env = append(os.Environ(),
			ensureProcessHelperEnv+"=1",
			ensureProcessRepoEnv+"="+repo,
			ensureProcessPathEnv+"="+target,
			ensureProcessBranchEnv+"="+branch,
		)
		out, err := cmd.CombinedOutput()
		if err != nil {
			return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
		}
		return nil
	}

	start := make(chan struct{})
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			errs[i] = run()
		}(i)
	}
	close(start)
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("process %d: %v", i, err)
		}
	}
	if got := ensureGit(t, target, "branch", "--show-current"); got != branch {
		t.Fatalf("branch = %q", got)
	}
}

func TestEnsureFailureCleansCreatedBranchAndPath(t *testing.T) {
	repo := initTempRepo(t, "master")
	installFailingGitAfterWorktreeAdd(t)

	target := filepath.Join(t.TempDir(), "wt-fail")
	_, err := Ensure(context.Background(), EnsureOptions{
		Repo: repo, Path: target, Branch: "feature/fail",
	})
	if err == nil {
		t.Fatal("expected checkout failure from smudge filter")
	}
	if ensureBranchExists(t, repo, "feature/fail") {
		t.Fatalf("failed Ensure left branch behind; error: %v", err)
	}
	if _, statErr := os.Lstat(target); !os.IsNotExist(statErr) {
		t.Fatalf("failed Ensure left path behind: %v (ensure error: %v)", statErr, err)
	}
	if got := ensureGit(t, repo, "worktree", "list", "--porcelain"); strings.Contains(got, target) {
		t.Fatalf("failed Ensure left worktree registration: %s", got)
	}
}

func TestEnsureFailurePreservesExistingBranch(t *testing.T) {
	repo := initTempRepo(t, "master")
	ensureGit(t, repo, "branch", "feature/existing")
	installFailingGitAfterWorktreeAdd(t)

	target := filepath.Join(t.TempDir(), "wt-fail")
	if _, err := Ensure(context.Background(), EnsureOptions{
		Repo: repo, Path: target, Branch: "feature/existing",
	}); err == nil {
		t.Fatal("expected checkout failure from smudge filter")
	}
	if !ensureBranchExists(t, repo, "feature/existing") {
		t.Fatal("failed attach deleted a pre-existing branch")
	}
	if _, statErr := os.Lstat(target); !os.IsNotExist(statErr) {
		t.Fatalf("failed attach left path behind: %v", statErr)
	}
}

func TestEnsureLeavesNoMetadataOrTempFiles(t *testing.T) {
	repo := initTempRepo(t, "master")
	target := filepath.Join(t.TempDir(), "wt")
	var output bytes.Buffer
	var commands [][]string
	result, err := Ensure(context.Background(), EnsureOptions{
		Repo: repo, Path: target, Branch: "feature/no-trace",
		Output: &output,
		OnGitCommand: func(args []string) {
			commands = append(commands, append([]string(nil), args...))
		},
	})
	if err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	if result.Outcome != EnsureOutcomeCreated {
		t.Fatalf("outcome = %q", result.Outcome)
	}
	if len(commands) != 1 || len(commands[0]) != 6 || commands[0][0] != "worktree" || commands[0][1] != "add" {
		t.Fatalf("commands = %v, want one worktree add", commands)
	}
	if output.Len() == 0 {
		t.Fatal("expected git checkout output to be streamed to Output")
	}

	commands = nil
	result, err = Ensure(context.Background(), EnsureOptions{
		Repo: repo, Path: target, Branch: "feature/no-trace",
		OnGitCommand: func(args []string) { commands = append(commands, args) },
	})
	if err != nil || result.Outcome != EnsureOutcomeReused {
		t.Fatalf("reuse result=%+v err=%v", result, err)
	}
	if len(commands) != 0 {
		t.Fatalf("reuse ran git mutations: %v", commands)
	}

	checkTree := func(root string) {
		t.Helper()
		err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			name := d.Name()
			lower := strings.ToLower(name)
			if strings.HasSuffix(lower, ".lock") ||
				strings.Contains(lower, "claim") ||
				strings.Contains(lower, "marker") ||
				strings.HasPrefix(lower, ".eluc") ||
				strings.HasPrefix(lower, ".wrk") ||
				strings.Contains(lower, "ensure") {
				t.Errorf("unexpected metadata/temp entry: %s", path)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	checkTree(filepath.Join(repo, ".git"))
	checkTree(target)
}

func ensureGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s in %s: %v\n%s", strings.Join(args, " "), dir, err, out)
	}
	return strings.TrimSpace(string(out))
}

func ensureBranchExists(t *testing.T, repo, branch string) bool {
	t.Helper()
	cmd := exec.Command("git", "-C", repo, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch)
	err := cmd.Run()
	if err == nil {
		return true
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
		return false
	}
	t.Fatalf("check branch %s: %v", branch, err)
	return false
}

// installFailingGitAfterWorktreeAdd puts a git wrapper first on PATH. The
// real git completes `worktree add` (leaving branch, registration, and
// directory behind), then the wrapper reports failure to Ensure. This is the
// post-write failure shape that cleanup must undo without disturbing a branch
// that existed before the call.
func installFailingGitAfterWorktreeAdd(t *testing.T) {
	t.Helper()
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	script := fmt.Sprintf(`#!/bin/sh
case " $* " in
  *" worktree add "*)
    %s "$@" || exit $?
    echo "simulated failure after worktree add" >&2
    exit 1
    ;;
esac
exec %s "$@"
`, shellQuotePath(realGit), shellQuotePath(realGit))
	wrapper := filepath.Join(dir, "git")
	if err := os.WriteFile(wrapper, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func shellQuotePath(path string) string {
	return "'" + strings.ReplaceAll(path, "'", `'\''`) + "'"
}
