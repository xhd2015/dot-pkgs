package worktree

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	gitcmd "github.com/xhd2015/dot-pkgs/go-pkgs/git/cmd"
)

// EnsureMode controls how Ensure treats an existing branch.
type EnsureMode int

const (
	// EnsureReuse converges an existing branch or registered worktree onto the
	// requested path. An existing branch that is not checked out is attached;
	// an existing matching worktree is reused. Neither is reset or moved.
	EnsureReuse EnsureMode = iota
	// EnsureCreate requires both the branch and path to be new. Existing state
	// is reported as a typed conflict without changing it. It is intended for
	// explicit create endpoints, not for retrying a launch.
	EnsureCreate
)

// EnsureOutcome describes which standard Git state Ensure converged to.
type EnsureOutcome string

const (
	EnsureOutcomeCreated  EnsureOutcome = "created"  // branch and worktree were created
	EnsureOutcomeAttached EnsureOutcome = "attached" // existing branch was attached to a newly created worktree
	EnsureOutcomeReused   EnsureOutcome = "reused"   // matching registered worktree already existed
)

// EnsureOptions describes one desired linked worktree.
//
// Repo is any checkout of the repository. Path must be absolute. Branch is
// the branch name to check out. StartPoint is only used when Branch does not
// exist yet; it defaults to HEAD. If StartPoint is omitted and the branch is
// already present, the branch is attached at its current tip without resetting
// it.
type EnsureOptions struct {
	Repo       string
	Path       string
	Branch     string
	StartPoint string
	Mode       EnsureMode

	// Output, when non-nil, receives the combined stdout/stderr of Git mutation
	// commands. Reads and bookkeeping do not write to it.
	Output io.Writer
	// OnGitCommand, when non-nil, is called with the argument vector (without
	// the leading "git") immediately before each Git mutation command.
	OnGitCommand func(args []string)
}

// EnsureResult is the converged worktree and how it was reached.
type EnsureResult struct {
	Entry         Entry
	Outcome       EnsureOutcome
	BranchCreated bool
}

// WorktreeExistsError is returned by EnsureCreate when a registered worktree
// already occupies the requested path on the requested branch.
type WorktreeExistsError struct {
	Path   string
	Branch string
}

func (e *WorktreeExistsError) Error() string {
	return fmt.Sprintf("worktree already exists at %s on branch %s", e.Path, e.Branch)
}

// PathRegisteredOnOtherBranchError is returned when the path is a registered
// worktree on another branch.
type PathRegisteredOnOtherBranchError struct {
	Path           string
	Branch         string
	ExistingBranch string
}

func (e *PathRegisteredOnOtherBranchError) Error() string {
	return fmt.Sprintf("path %s is a registered worktree on branch %q, not %q", e.Path, e.ExistingBranch, e.Branch)
}

// BranchCheckedOutElsewhereError is returned when another registered worktree
// already has the requested branch checked out.
type BranchCheckedOutElsewhereError struct {
	Branch string
	Path   string
}

func (e *BranchCheckedOutElsewhereError) Error() string {
	return fmt.Sprintf("branch %q is already checked out at %s", e.Branch, e.Path)
}

// PathUnregisteredError is returned when the target path exists but is not a
// registered worktree. Ensure never populates, moves, or deletes such a path.
type PathUnregisteredError struct {
	Path string
}

func (e *PathUnregisteredError) Error() string {
	return fmt.Sprintf("worktree path already exists and is not registered: %s", e.Path)
}

// WorktreeDeadError is returned when Git registers a worktree whose directory
// is missing or unusable. Ensure does not recreate or delete it.
type WorktreeDeadError struct {
	Path   string
	Branch string
}

func (e *WorktreeDeadError) Error() string {
	return fmt.Sprintf("registered worktree is missing or unusable: %s (branch %q)", e.Path, e.Branch)
}

// BranchExistsError is returned by EnsureCreate when the branch already exists
// and is not checked out anywhere.
type BranchExistsError struct {
	Branch string
}

func (e *BranchExistsError) Error() string {
	return fmt.Sprintf("branch already exists: %s", e.Branch)
}

// PathIsMainCheckoutError is returned when the target path is the repository's
// main checkout rather than a linked worktree.
type PathIsMainCheckoutError struct {
	Path string
}

func (e *PathIsMainCheckoutError) Error() string {
	return fmt.Sprintf("path is the main checkout, not a linked worktree: %s", e.Path)
}

// LockUnavailableError is returned before mutation when Ensure cannot acquire
// the repository's cross-process worktree-creation coordination lock.
type LockUnavailableError struct {
	Repo string
	Err  error
}

func (e *LockUnavailableError) Error() string {
	return fmt.Sprintf("cannot lock repository worktree metadata for %s: %v", e.Repo, e.Err)
}

func (e *LockUnavailableError) Unwrap() error { return e.Err }

// Ensure makes the requested linked worktree exist, converging on standard Git
// state only: branch refs, registered worktrees, and the target directory.
// It creates no lock, claim, marker, or temporary files.
//
// The operation is serialized per repository across processes and is
// idempotent:
//   - a matching registered worktree is reused without running checkout or
//     resetting its branch;
//   - an existing not-checked-out branch is attached with `git worktree add`
//     without `-b`, which also recovers a branch left by an interrupted add;
//   - a missing branch is created from StartPoint;
//   - conflicting paths, branches checked out elsewhere, and unusable dead
//     registrations are returned as typed errors without deletion.
func Ensure(ctx context.Context, opts EnsureOptions) (EnsureResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return EnsureResult{}, err
	}
	if strings.TrimSpace(opts.Repo) == "" {
		return EnsureResult{}, fmt.Errorf("repository path is required")
	}
	if strings.TrimSpace(opts.Path) == "" {
		return EnsureResult{}, fmt.Errorf("worktree path is required")
	}
	if !filepath.IsAbs(opts.Path) {
		return EnsureResult{}, fmt.Errorf("worktree path must be absolute: %s", opts.Path)
	}
	if strings.TrimSpace(opts.Branch) == "" || opts.Branch == "HEAD" {
		return EnsureResult{}, fmt.Errorf("branch name is required")
	}

	repo, err := normalizeExistingDir(opts.Repo)
	if err != nil {
		return EnsureResult{}, fmt.Errorf("resolve repository: %w", err)
	}
	path := normalizePath(opts.Path)
	if err := checkBranchName(ctx, repo, opts.Branch); err != nil {
		return EnsureResult{}, err
	}
	commonDir, err := repoCommonDir(ctx, repo)
	if err != nil {
		return EnsureResult{}, err
	}
	unlock, err := lockEnsureRepository(ctx, commonDir)
	if err != nil {
		return EnsureResult{}, &LockUnavailableError{Repo: repo, Err: err}
	}
	defer unlock()

	if err := ctx.Err(); err != nil {
		return EnsureResult{}, err
	}
	return ensureLocked(ctx, opts, repo, path)
}

func ensureLocked(ctx context.Context, opts EnsureOptions, repo, path string) (EnsureResult, error) {
	entries, err := ListCtx(ctx, repo)
	if err != nil {
		return EnsureResult{}, err
	}

	// A registered worktree at the target path is decided first: it is either
	// already the answer, or somebody else's checkout that must stay untouched.
	for _, wt := range entries {
		if !samePath(wt.Path, path) {
			continue
		}
		if wt.IsMain {
			return EnsureResult{}, &PathIsMainCheckoutError{Path: path}
		}
		if !worktreeDirectoryUsable(wt.Path) {
			return EnsureResult{}, &WorktreeDeadError{Path: path, Branch: wt.Branch}
		}
		if wt.Branch != opts.Branch {
			return EnsureResult{}, &PathRegisteredOnOtherBranchError{
				Path:           path,
				Branch:         opts.Branch,
				ExistingBranch: wt.Branch,
			}
		}
		if opts.Mode == EnsureCreate {
			return EnsureResult{}, &WorktreeExistsError{Path: path, Branch: opts.Branch}
		}
		return EnsureResult{Entry: wt, Outcome: EnsureOutcomeReused}, nil
	}

	// Any pre-existing unregistered path, including an empty directory, is not
	// ours to adopt or remove. A hard-crashed add can leave such a directory;
	// without a marker file there is no safe way to distinguish it from user
	// data.
	if _, err := os.Lstat(path); err == nil {
		return EnsureResult{}, &PathUnregisteredError{Path: path}
	} else if !os.IsNotExist(err) {
		return EnsureResult{}, fmt.Errorf("inspect worktree path %s: %w", path, err)
	}

	for _, wt := range entries {
		if wt.Branch != opts.Branch {
			continue
		}
		return EnsureResult{}, &BranchCheckedOutElsewhereError{Branch: opts.Branch, Path: wt.Path}
	}

	_, branchExists, err := branchTip(ctx, repo, opts.Branch)
	if err != nil {
		return EnsureResult{}, err
	}
	if branchExists && opts.Mode == EnsureCreate {
		return EnsureResult{}, &BranchExistsError{Branch: opts.Branch}
	}

	if branchExists {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return EnsureResult{}, fmt.Errorf("create worktree parent directory: %w", err)
		}
		args := []string{"worktree", "add", "--", path, opts.Branch}
		if _, err := runMutationGit(ctx, repo, opts.Output, opts.OnGitCommand, args...); err != nil {
			return EnsureResult{}, cleanupFailedAdd(ctx, repo, path, opts.Branch, "", false, err)
		}
		entry, err := requireRegisteredWorktree(ctx, repo, path, opts.Branch)
		if err != nil {
			return EnsureResult{}, err
		}
		return EnsureResult{Entry: entry, Outcome: EnsureOutcomeAttached}, nil
	}

	startPoint := strings.TrimSpace(opts.StartPoint)
	explicitStartPoint := startPoint != ""
	if startPoint == "" {
		startPoint = "HEAD"
	}
	startCommit, err := resolveCommit(ctx, repo, startPoint)
	if err != nil {
		return EnsureResult{}, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return EnsureResult{}, fmt.Errorf("create worktree parent directory: %w", err)
	}
	args := []string{"worktree", "add", "-b", opts.Branch, "--", path}
	if explicitStartPoint {
		args = append(args, startCommit)
	}
	if _, err := runMutationGit(ctx, repo, opts.Output, opts.OnGitCommand, args...); err != nil {
		return EnsureResult{}, cleanupFailedAdd(ctx, repo, path, opts.Branch, startCommit, true, err)
	}
	entry, err := requireRegisteredWorktree(ctx, repo, path, opts.Branch)
	if err != nil {
		return EnsureResult{}, err
	}
	return EnsureResult{Entry: entry, Outcome: EnsureOutcomeCreated, BranchCreated: true}, nil
}

func checkBranchName(ctx context.Context, repo, branch string) error {
	if strings.HasPrefix(branch, "-") {
		return fmt.Errorf("invalid branch name: %s", branch)
	}
	if _, err := runReadGit(ctx, repo, "check-ref-format", "--branch", branch); err != nil {
		return fmt.Errorf("invalid branch name %s: %w", branch, err)
	}
	return nil
}

func branchTip(ctx context.Context, repo, branch string) (string, bool, error) {
	if err := ctx.Err(); err != nil {
		return "", false, err
	}
	out, ok, err := gitcmd.RunOptional(ctx, repo, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch)
	if err != nil {
		return "", false, fmt.Errorf("resolve branch %s: %w", branch, err)
	}
	if !ok {
		return "", false, nil
	}
	tip := strings.TrimSpace(out)
	return tip, tip != "", nil
}

func resolveCommit(ctx context.Context, repo, ref string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	out, ok, err := gitcmd.RunOptional(ctx, repo, "rev-parse", "--verify", "--quiet", ref+"^{commit}")
	if err != nil {
		return "", fmt.Errorf("resolve start point %s: %w", ref, err)
	}
	commit := strings.TrimSpace(out)
	if !ok || commit == "" {
		return "", fmt.Errorf("start point not found: %s", ref)
	}
	return commit, nil
}

func requireRegisteredWorktree(ctx context.Context, repo, path, branch string) (Entry, error) {
	entries, err := ListCtx(ctx, repo)
	if err != nil {
		return Entry{}, err
	}
	for _, wt := range entries {
		if !samePath(wt.Path, path) {
			continue
		}
		if wt.IsMain {
			return Entry{}, &PathIsMainCheckoutError{Path: path}
		}
		if !worktreeDirectoryUsable(wt.Path) {
			return Entry{}, &WorktreeDeadError{Path: path, Branch: wt.Branch}
		}
		if wt.Branch != branch {
			return Entry{}, &PathRegisteredOnOtherBranchError{Path: path, Branch: branch, ExistingBranch: wt.Branch}
		}
		return wt, nil
	}
	return Entry{}, &WorktreeDeadError{Path: path, Branch: branch}
}

func worktreeDirectoryUsable(path string) bool {
	target := normalizePath(path)
	info, err := os.Stat(target)
	if err != nil || !info.IsDir() {
		return false
	}
	return IsInsideWorkTree(target)
}

// cleanupFailedAdd removes only the worktree and directory this invocation
// made. It never touches a pre-existing path and only deletes a branch that did
// not exist before the call and is still at the requested start commit.
func cleanupFailedAdd(ctx context.Context, repo, path, branch, startCommit string, branchCreatedByCall bool, addErr error) error {
	cleanupCtx := context.WithoutCancel(ctx)
	var cleanupErrs []string

	entries, listErr := ListCtx(cleanupCtx, repo)
	if listErr != nil {
		cleanupErrs = append(cleanupErrs, fmt.Sprintf("inspect after failure: %v", listErr))
	} else {
		for _, wt := range entries {
			if !samePath(wt.Path, path) || wt.Branch != branch {
				continue
			}
			if wt.IsMain {
				cleanupErrs = append(cleanupErrs, "target path is the main checkout")
				continue
			}
			if _, err := runMutationGit(cleanupCtx, repo, nil, nil, "worktree", "remove", "--force", path); err != nil {
				cleanupErrs = append(cleanupErrs, fmt.Sprintf("git worktree remove: %v", err))
			}
			break
		}
	}

	if _, err := os.Lstat(path); err == nil {
		entries, listErr := ListCtx(cleanupCtx, repo)
		registered := false
		if listErr == nil {
			for _, wt := range entries {
				if samePath(wt.Path, path) {
					registered = true
					break
				}
			}
		}
		if !registered {
			if err := os.RemoveAll(path); err != nil {
				cleanupErrs = append(cleanupErrs, fmt.Sprintf("remove partial directory: %v", err))
			}
		}
	} else if !os.IsNotExist(err) {
		cleanupErrs = append(cleanupErrs, fmt.Sprintf("inspect path: %v", err))
	}

	if branchCreatedByCall {
		tip, exists, err := branchTip(cleanupCtx, repo, branch)
		if err != nil {
			cleanupErrs = append(cleanupErrs, fmt.Sprintf("inspect branch: %v", err))
		} else if exists && startCommit != "" && tip == startCommit {
			if _, err := runMutationGit(cleanupCtx, repo, nil, nil, "branch", "-D", branch); err != nil {
				cleanupErrs = append(cleanupErrs, fmt.Sprintf("delete created branch: %v", err))
			}
		}
	}

	if len(cleanupErrs) == 0 {
		return addErr
	}
	return fmt.Errorf("%w; cleanup failed: %s", addErr, strings.Join(cleanupErrs, "; "))
}

func normalizeExistingDir(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("not a directory: %s", path)
	}
	return resolved, nil
}

func repoCommonDir(ctx context.Context, repo string) (string, error) {
	out, err := runReadGit(ctx, repo, "rev-parse", "--git-common-dir")
	if err != nil {
		return "", fmt.Errorf("resolve git common directory: %w", err)
	}
	common := strings.TrimSpace(out)
	if common == "" {
		return "", fmt.Errorf("empty git common directory")
	}
	if !filepath.IsAbs(common) {
		common = filepath.Join(repo, common)
	}
	return filepath.EvalSymlinks(filepath.Clean(common))
}

func runReadGit(ctx context.Context, repo string, args ...string) (string, error) {
	text, err := runEnsureGit(ctx, repo, nil, nil, args...)
	return strings.TrimSpace(text), err
}

func runMutationGit(ctx context.Context, repo string, output io.Writer, onCommand func([]string), args ...string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if onCommand != nil {
		onCommand(append([]string(nil), args...))
	}
	return runEnsureGit(ctx, repo, output, logGitVerbose, args...)
}

func runEnsureGit(ctx context.Context, repo string, output io.Writer, log func([]string), args ...string) (string, error) {
	fullArgs := append([]string{"-C", repo}, args...)
	if log != nil {
		log(fullArgs)
	}
	var buf bytes.Buffer
	writer := io.Writer(&buf)
	if output != nil {
		writer = io.MultiWriter(&buf, output)
	}
	command := exec.CommandContext(ctx, "git", fullArgs...)
	command.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0")
	command.Stdout = writer
	command.Stderr = writer
	err := command.Run()
	text := strings.TrimSpace(buf.String())
	if err != nil {
		last := lastNonEmptyLine(text)
		if last == "" {
			return text, fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
		}
		return text, fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, last)
	}
	return text, nil
}

func lastNonEmptyLine(text string) string {
	lines := strings.Split(text, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line != "" {
			return line
		}
	}
	return ""
}

// ensureRepositoryLocks serializes worktree mutations per canonical
// git-common-dir. The map only holds in-process mutexes; it never creates
// files. The OS lock is taken on an already-existing Git metadata file.
var ensureRepositoryLocks sync.Map // map[string]chan struct{}

func lockEnsureRepository(ctx context.Context, commonDir string) (func(), error) {
	key := filepath.Clean(commonDir)
	lockValue, _ := ensureRepositoryLocks.LoadOrStore(key, make(chan struct{}, 1))
	processLock := lockValue.(chan struct{})
	select {
	case processLock <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	releaseProcess := func() { <-processLock }

	unlockProcess, err := lockExistingRepoMetadata(commonDir)
	if err != nil {
		releaseProcess()
		return nil, err
	}
	return func() {
		unlockProcess()
		releaseProcess()
	}, nil
}
