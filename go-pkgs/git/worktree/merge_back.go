package worktree

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/xhd2015/dot-pkgs/go-pkgs/git/cmd"
	"github.com/xhd2015/dot-pkgs/go-pkgs/git/rebasehook"
	"github.com/xhd2015/dot-pkgs/go-pkgs/pathfmt"
	"github.com/xhd2015/gitops/git"
)

// ErrConfirmationRequired is returned when merge/rebase mutations need user
// confirmation but stdin is not interactive.
var ErrConfirmationRequired = errors.New("stdin is not a terminal; cannot prompt for confirmation")

// PlannedCommand is one git command MergeBack would execute.
type PlannedCommand struct {
	Dir  string   // -C argument
	Args []string // git subcommand args (without the "git" prefix)
	// Done marks a command that already ran while the plan was being decided.
	// It stays in the plan so the printed plan names every command that touched
	// the repository, but executing the plan must skip it.
	Done bool
}

func (c PlannedCommand) String() string {
	return fmt.Sprintf("git -C %s %s", c.Dir, strings.Join(c.Args, " "))
}

// MergeBackPlan describes the git operations MergeBack would perform.
type MergeBackPlan struct {
	Relation     string // "same", "ancestor", "ahead", "diverged"
	Branch       string
	Commands     []PlannedCommand
	NeedsConfirm bool
	TargetLabel  string
	// keepPaused leaves a conflicting replay in progress instead of aborting
	// it. It is not part of the printed plan: it changes what happens on
	// failure, not what the plan intends to do.
	keepPaused bool
}

// MergeBackOptions configures a merge-back operation.
type MergeBackOptions struct {
	SourcePath string
	TargetPath string
	DryRun     bool
	Remove     bool
	// Confirm is called before executing when plan.NeedsConfirm.
	// Must return (true, nil) to proceed. (false, nil) aborts cleanly.
	// nil + NeedsConfirm → ErrConfirmationRequired (non-interactive).
	Confirm func(plan MergeBackPlan) (bool, error)

	// TmpDir is the parent directory for temporary worktrees used on the
	// dirty-diverged path. Empty uses os.TempDir() (product-neutral; not WRK_HOME).
	TmpDir string

	// StashLabel is the message for git stash push -m during dirty migration.
	// Empty uses a product-neutral default ("merge-back"), not "wrk-merge-back".
	StashLabel string

	// FetchTimeout bounds the pre-land fetch of main's upstream. Zero uses the
	// package default for FetchFailure (5s advisory, 60s required).
	FetchTimeout time.Duration

	// FetchFailure decides what an unreachable upstream means: FetchWarn skips
	// the refresh and lands anyway, FetchFail stops the land.
	FetchFailure FetchFailureMode

	// NoFetch turns the refresh off entirely (wrk --no-fetch): no fetch, no
	// replay, not even a warning.
	NoFetch bool

	// RefuseMergeInRange rejects a replay of a branch whose range contains merge
	// commits. A replay flattens those merges, so a caller whose users expect
	// their branch topology preserved sets this and reports the refusal.
	RefuseMergeInRange bool

	// KeepRebaseOnConflict leaves a replay paused when it conflicts, instead of
	// aborting it. A CLI wants the abort: a half-replayed checkout is a trap on
	// the next command. An interactive caller that offers the user a conflict
	// resolver wants the pause, because aborting throws away the conflict set it
	// would have shown. Either way the checkout is left in a known state.
	KeepRebaseOnConflict bool

	// Stdout receives dry-run plan listing. nil uses os.Stdout.
	Stdout io.Writer

	// Stderr receives advisory lines (a skipped refresh). nil uses os.Stderr.
	Stderr io.Writer
}

func mergeBackStdout(opts MergeBackOptions) io.Writer {
	if opts.Stdout != nil {
		return opts.Stdout
	}
	return os.Stdout
}

func mergeBackStderr(opts MergeBackOptions) io.Writer {
	if opts.Stderr != nil {
		return opts.Stderr
	}
	return os.Stderr
}

// MergeBackResult describes the outcome of a merge-back operation.
type MergeBackResult struct {
	SourcePath string
	TargetPath string
	Branch     string
	Relation   string
	Action     string // "noop", "merged", "rebased-and-merged", "removed", "dry-run", "aborted"
	Message    string
}

// MergeBack merges a linked worktree branch into a target checkout.
func MergeBack(opts MergeBackOptions) (*MergeBackResult, error) {
	sourceAbs, err := filepath.Abs(opts.SourcePath)
	if err != nil {
		return nil, fmt.Errorf("resolve source path: %w", err)
	}

	if !IsLinked(sourceAbs) {
		return nil, fmt.Errorf("%s is not a linked worktree", sourceAbs)
	}

	mainRepo, err := ReadMainRepo(sourceAbs)
	if err != nil {
		return nil, err
	}

	targetAbs := mainRepo
	if opts.TargetPath != "" {
		targetAbs, err = filepath.Abs(opts.TargetPath)
		if err != nil {
			return nil, fmt.Errorf("resolve target path: %w", err)
		}
	}

	if samePath(sourceAbs, targetAbs) {
		return nil, fmt.Errorf("source and target are the same worktree")
	}

	targetMain, err := ResolveMainRepo(targetAbs)
	if err != nil {
		return nil, err
	}
	if !samePath(mainRepo, targetMain) {
		return nil, fmt.Errorf("target does not share the same main repository")
	}

	branch, err := ReadBranch(sourceAbs)
	if err != nil {
		return nil, err
	}

	// Exclusive-branch: refuse merge/delete when source or target branch is
	// checked out in more than one worktree (including dead registrations).
	// Runs before dry-run success plans and before any mutation so cascade and
	// --done branch -D cannot skip the guard.
	if err := EnsureBranchExclusive(mainRepo, branch); err != nil {
		return nil, err
	}
	targetBranch, err := ReadBranch(targetAbs)
	if err != nil {
		return nil, err
	}
	if err := EnsureBranchExclusive(mainRepo, targetBranch); err != nil {
		return nil, err
	}

	compareRef, err := worktreeRef(sourceAbs)
	if err != nil {
		return nil, err
	}
	mergeRef := compareRef
	if branch != "HEAD" {
		mergeRef = branch
	}

	compare, err := git.CompareBranches(targetAbs, compareRef, "HEAD")
	if err != nil {
		return nil, err
	}
	relation, included := relationFromCompare(compare.Relation)

	// A replay of the source onto main flattens any merge the source carries.
	// Callers whose users expect their branch topology preserved ask for the
	// replay to be refused instead, naming the alternative.
	if opts.RefuseMergeInRange && relation == "diverged" {
		merges, err := countMerges(targetAbs, "HEAD.."+mergeRef)
		if err != nil {
			return nil, err
		}
		if merges > 0 {
			return nil, fmt.Errorf("range contains %d merge commit(s); inspect it in the Rebase tool or terminal", merges)
		}
	}

	// Dirty check: only required when --rm (Remove: true) because the worktree
	// will be deleted. When Remove is false, the worktree stays — dirtiness is
	// irrelevant. Diverged + dirty + !Remove uses tmp worktree for rebase.
	dirtyErr := IsClean(sourceAbs)
	dirty := dirtyErr != nil
	if dirty && opts.Remove {
		return nil, dirtyErr
	}

	// Refresh main from its upstream (or origin/<branch>) before landing, so
	// push after land is not a non-FF surprise. Skip when the worktree HEAD is
	// already included in local main (remove/noop does not mutate main) or when
	// no remote can be resolved.
	var syncCmds []PlannedCommand
	var syncResult MainSyncResult
	if !included {
		syncCmds, syncResult, err = prepareMainRemoteSync(targetAbs, opts)
		if err != nil {
			return nil, err
		}
		if !opts.DryRun && !syncResult.Skipped() && len(syncCmds) > 0 {
			compare, err = git.CompareBranches(targetAbs, compareRef, "HEAD")
			if err != nil {
				return nil, err
			}
			relation, included = relationFromCompare(compare.Relation)
		}
	}
	// A skipped refresh means main may be behind its upstream, which changes
	// what the land should say: report it rather than landing silently on a
	// possibly stale tip.
	if syncResult.Warning != "" {
		fmt.Fprintf(mergeBackStderr(opts), "warning: %s\n", syncResult.Warning)
	}

	result := &MergeBackResult{
		SourcePath: sourceAbs,
		TargetPath: targetAbs,
		Branch:     branch,
		Relation:   relation,
	}

	plan, err := buildMergeBackPlan(mergeBackPlanInput{
		keepPaused: opts.KeepRebaseOnConflict,
		relation:    relation,
		branch:      mergeRef,
		sourcePath:  sourceAbs,
		targetPath:  targetAbs,
		mainRepo:    mainRepo,
		remove:      opts.Remove,
		targetLabel: targetLabel(targetAbs),
	})
	if err != nil {
		return nil, err
	}
	plan = prependCommands(plan, syncCmds)

	if included {
		if !opts.Remove {
			if opts.DryRun && len(syncCmds) > 0 {
				return printDryRun(result, MergeBackPlan{
					TargetLabel: plan.TargetLabel,
					Commands:    syncCmds,
				}, mergeBackStdout(opts))
			}
			result.Action = "noop"
			result.Message = fmt.Sprintf("branch %s is already included in %s", branch, plan.TargetLabel)
			return result, nil
		}
		if opts.DryRun {
			return printDryRun(result, plan, mergeBackStdout(opts))
		}
		if err := executeRemove(plan, sourceAbs, mainRepo, branch); err != nil {
			return nil, err
		}
		result.Action = "removed"
		result.Message = fmt.Sprintf("worktree removed: %s [branch: %s deleted]", sourceAbs, branch)
		return result, nil
	}

	// For diverged + dirty + !remove: use tmp worktree for rebase
	if relation == "diverged" && dirty && !opts.Remove {
		return mergeBackViaTmpWorktree(opts, result, sourceAbs, mainRepo, targetAbs, branch, mergeRef, syncCmds)
	}

	if opts.DryRun {
		return printDryRun(result, plan, mergeBackStdout(opts))
	}

	if plan.NeedsConfirm {
		if opts.Confirm == nil {
			return nil, ErrConfirmationRequired
		}
		confirmed, err := opts.Confirm(plan)
		if err != nil {
			return nil, err
		}
		if !confirmed {
			result.Action = "aborted"
			result.Message = "merge-back aborted"
			return result, nil
		}
	}

	resolved, err := executePlan(plan)
	if err != nil {
		return nil, err
	}

	switch relation {
	case "ahead":
		result.Action = "merged"
		result.Message = fmt.Sprintf("merged branch %s into %s", branch, plan.TargetLabel)
	case "diverged":
		result.Action = "rebased-and-merged"
		result.Message = conflictResolverNote(fmt.Sprintf("rebased and merged branch %s into %s", branch, plan.TargetLabel), resolved)
	}
	return result, nil
}

// mergeBackViaTmpWorktree handles the diverged+dirty+!Remove case by creating
// a temporary worktree, rebasing there, merging, and cleaning up.
func mergeBackViaTmpWorktree(
	opts MergeBackOptions,
	result *MergeBackResult,
	sourceAbs, mainRepo, targetAbs, branch, mergeRef string,
	syncCmds []PlannedCommand,
) (*MergeBackResult, error) {
	targetHEAD, err := revParseCommit(targetAbs, "HEAD")
	if err != nil {
		return nil, err
	}

	targetLabelStr := targetLabel(targetAbs)

	tmpPath, tmpBranch, err := createTmpWorktree(mainRepo, branch, mergeRef, opts.TmpDir)
	if err != nil {
		return nil, fmt.Errorf("create tmp worktree: %w", err)
	}
	defer cleanupTmpWorktree(mainRepo, tmpPath, tmpBranch)

	// Build tmp plan: rebase in tmp worktree, merge tmp branch
	tmpPlan := MergeBackPlan{
		Relation:     "diverged",
		Branch:       branch,
		TargetLabel:  targetLabelStr,
		NeedsConfirm: true,
		keepPaused:   opts.KeepRebaseOnConflict,
		Commands: []PlannedCommand{
			{Dir: tmpPath, Args: []string{"rebase", targetHEAD}},
			{Dir: targetAbs, Args: []string{"merge", "--ff-only", tmpBranch}},
		},
	}
	tmpPlan = prependCommands(tmpPlan, syncCmds)

	if opts.DryRun {
		return printDryRun(result, tmpPlan, mergeBackStdout(opts))
	}

	if tmpPlan.NeedsConfirm {
		if opts.Confirm == nil {
			return nil, ErrConfirmationRequired
		}
		confirmed, err := opts.Confirm(tmpPlan)
		if err != nil {
			return nil, err
		}
		if !confirmed {
			result.Action = "aborted"
			result.Message = "merge-back aborted"
			return result, nil
		}
	}

	resolved, err := executePlan(tmpPlan)
	if err != nil {
		return nil, err
	}

	// Stash user's dirty changes from source, test them against the
	// rebased HEAD in tmp, then migrate them back to source after
	// the branch ref is updated.
	if err := migrateDirtyChanges(sourceAbs, mainRepo, tmpPath, branch, opts.StashLabel); err != nil {
		return nil, err
	}

	// Force-update the source branch to the rebased position.
	tmpCommit, err := revParseCommit(mainRepo, tmpBranch)
	if err != nil {
		return nil, fmt.Errorf("resolve tmp branch commit: %w", err)
	}
	if err := runGit(mainRepo, "update-ref", "refs/heads/"+branch, tmpCommit); err != nil {
		return nil, fmt.Errorf("update source branch ref: %w", err)
	}

	// Reset source worktree to clean rebased HEAD.
	if err := runGit(sourceAbs, "reset", "--hard", "HEAD"); err != nil {
		return nil, fmt.Errorf("sync source worktree: %w", err)
	}
	if err := runGit(sourceAbs, "clean", "-fd"); err != nil {
		return nil, fmt.Errorf("clean source worktree: %w", err)
	}

	// Restore migrated dirty changes onto source.
	// Use apply (not pop): modern git deletes refs/stash and its reflog when the
	// last stash entry is dropped/popped, so pop would erase the StashLabel from
	// history. Drop only when another stash entry remains below (pre-existing).
	if err := runGit(sourceAbs, "stash", "apply"); err != nil {
		return nil, fmt.Errorf("restore dirty changes to source: %w", err)
	}
	if err := dropStashTopIfNotLast(sourceAbs); err != nil {
		return nil, err
	}

	result.Action = "rebased-and-merged"
	result.Message = conflictResolverNote(fmt.Sprintf("rebased and merged branch %s into %s", branch, tmpPlan.TargetLabel), resolved)
	return result, nil
}

// conflictResolverNote appends what the repository's on-conflict resolver did,
// so the land summary names it instead of silently hiding that a conflict was
// rewritten rather than merged.
func conflictResolverNote(message string, resolved int) string {
	if resolved <= 0 {
		return message
	}
	return fmt.Sprintf("%s (%d conflicted path(s) resolved by the repository's on-conflict hook)", message, resolved)
}

// defaultStashLabel is the product-neutral stash -m message when StashLabel is empty.
const defaultStashLabel = "merge-back"

// resolveStashLabel returns opts label or the neutral default.
func resolveStashLabel(label string) string {
	if label == "" {
		return defaultStashLabel
	}
	return label
}

// dropStashTopIfNotLast drops stash@{0} when at least one older stash entry
// remains. When stash@{0} is the only entry, it is left in place: modern git
// deletes refs/stash (and its reflog) when the last stash is dropped, which
// would erase the StashLabel from stash history. Leaving the sole entry keeps
// the label observable via `git stash list` / `git reflog show stash`.
func dropStashTopIfNotLast(dir string) error {
	list, err := cmd.Run(context.Background(), dir, "stash", "list")
	if err != nil {
		return err
	}
	lines := 0
	for _, line := range strings.Split(strings.TrimSpace(list), "\n") {
		if strings.TrimSpace(line) != "" {
			lines++
		}
	}
	if lines <= 1 {
		// Sole entry (or empty): keep so the label remains in stash history.
		return nil
	}
	if err := runGit(dir, "stash", "drop"); err != nil {
		return fmt.Errorf("drop migrated stash: %w", err)
	}
	return nil
}

// migrateDirtyChanges stashes dirty tracked+untracked changes from source,
// applies them to tmp (the rebased worktree) to check for conflicts, then
// re-stashes them on tmp. If apply-on-tmp conflicts, the source stash is
// preserved so the user can manually resolve on source.
// stashLabel is the git stash push -m message (empty → defaultStashLabel).
func migrateDirtyChanges(sourceAbs, mainRepo, tmpPath, branch, stashLabel string) error {
	label := resolveStashLabel(stashLabel)

	// git stash push includes untracked files (-u) but not ignored.
	// On clean worktrees this is a no-op (empty stash).
	// We push first, then check if anything was stashed.
	if err := runGit(sourceAbs, "stash", "push", "-u", "-m", label); err != nil {
		return fmt.Errorf("stash dirty changes: %w", err)
	}

	// Check if stash was actually created (dirty worktree may have been clean).
	stashList, err := cmd.Run(context.Background(), sourceAbs, "stash", "list", "-1")
	if err != nil {
		return err
	}
	if !strings.Contains(stashList, label) {
		// Source was clean — nothing to migrate.
		return nil
	}

	// Apply the stash to the tmp worktree (rebased HEAD) to detect conflicts.
	if err := runGit(tmpPath, "stash", "apply"); err != nil {
		// Conflict: working tree has conflict markers, stash survives.
		// Clean up tmp, pop stash back on source, report error.
		runGit(tmpPath, "reset", "--hard", "HEAD")
		runGit(tmpPath, "clean", "-fd")
		runGit(sourceAbs, "stash", "pop")
		return fmt.Errorf("dirty changes conflict with rebase — resolve manually, then retry: %w", err)
	}

	// Applied cleanly on tmp. Drop the original stash (we'll re-stash from tmp).
	if err := runGit(sourceAbs, "stash", "drop"); err != nil {
		return fmt.Errorf("drop original stash: %w", err)
	}

	// Re-stash from tmp — this captures the user's changes relative to
	// the rebased HEAD. After source branch is update-ref'd and reset,
	// we'll pop this stash on source.
	if err := runGit(tmpPath, "stash", "push", "-u", "-m", label); err != nil {
		return fmt.Errorf("re-stash from tmp: %w", err)
	}

	return nil
}

func runGit(dir string, args ...string) error {
	fullArgs := append([]string{"-C", dir}, args...)
	logGitVerbose(fullArgs)
	cmd := exec.Command("git", fullArgs...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("git %v: %w\n%s", args, err, combinedOutput(out))
	}
	return nil
}

func combinedOutput(out []byte) string { return strings.TrimSpace(string(out)) }

// resolveTmpWorktreesDir returns the parent for temporary worktrees.
// Empty tmpDir uses os.TempDir() — product-neutral, no WRK_HOME required.
func resolveTmpWorktreesDir(tmpDir string) string {
	if tmpDir != "" {
		return tmpDir
	}
	return os.TempDir()
}

func createTmpWorktree(mainRepo, sourceBranch, mergeRef, tmpDir string) (tmpPath, tmpBranch string, err error) {
	worktreesDir := resolveTmpWorktreesDir(tmpDir)
	if err := os.MkdirAll(worktreesDir, 0755); err != nil {
		return "", "", err
	}

	basename := filepath.Base(mainRepo)
	pathToken := sanitizeBranchToken(sourceBranch)
	date := resolveDate()

	for suffix := 0; suffix < 100; suffix++ {
		// tmp branch: source-branch-tmp-rebase-<random8>
		candidateBranch := sourceBranch + "-tmp-rebase-" + random8()

		// tmp path with optional suffix for directory collision
		name := fmt.Sprintf("%s-%s-%s-tmp-rebase", basename, pathToken, date)
		if suffix > 0 {
			name = fmt.Sprintf("%s-%d", name, suffix)
		}
		candidatePath := filepath.Join(worktreesDir, name)

		if _, statErr := os.Stat(candidatePath); statErr == nil {
			continue // directory already exists, try next suffix
		}

		// Create tmp worktree with the branch
		if err := runGit(mainRepo, "worktree", "add", "-b", candidateBranch, candidatePath, mergeRef); err != nil {
			// Branch collision? Try again with a new random branch name.
			continue
		}

		return candidatePath, candidateBranch, nil
	}

	return "", "", fmt.Errorf("could not create tmp worktree after 100 attempts")
}

func cleanupTmpWorktree(mainRepo, tmpPath, tmpBranch string) {
	removeArgs := []string{"-C", mainRepo, "worktree", "remove", "--force", tmpPath}
	logGitVerbose(removeArgs)
	exec.Command("git", removeArgs...).Run()
	branchArgs := []string{"-C", mainRepo, "branch", "-D", tmpBranch}
	logGitVerbose(branchArgs)
	exec.Command("git", branchArgs...).Run()
}

func resolveDate() string {
	if v := os.Getenv("WRK_DATE"); v != "" {
		return v
	}
	return time.Now().Format("2006-01-02")
}

func sanitizeBranchToken(branch string) string {
	return strings.ReplaceAll(branch, "/", "-")
}

func random8() string {
	b := make([]byte, 4)
	rand.Read(b)
	return hex.EncodeToString(b)
}

type mergeBackPlanInput struct {
	keepPaused  bool
	relation    string
	branch      string
	sourcePath  string
	targetPath  string
	mainRepo    string
	remove      bool
	targetLabel string
}

func relationFromCompare(relation git.BranchRelation) (string, bool) {
	switch relation {
	case git.BranchRelationSame:
		return "same", true
	case git.BranchRelationAIsAncestorOfB:
		return "ancestor", true
	case git.BranchRelationBIsAncestorOfA:
		return "ahead", false
	case git.BranchRelationDiverged:
		return "diverged", false
	default:
		return "unknown", false
	}
}

func buildMergeBackPlan(in mergeBackPlanInput) (MergeBackPlan, error) {
	plan := MergeBackPlan{
		Relation:     in.relation,
		Branch:       in.branch,
		TargetLabel:  in.targetLabel,
		NeedsConfirm: in.relation == "ahead" || in.relation == "diverged",
		keepPaused:   in.keepPaused,
	}

	switch in.relation {
	case "ahead":
		plan.Commands = append(plan.Commands, PlannedCommand{
			Dir:  in.targetPath,
			Args: []string{"merge", "--ff-only", in.branch},
		})
	case "diverged":
		targetHEAD, err := revParseCommit(in.targetPath, "HEAD")
		if err != nil {
			return plan, err
		}
		plan.Commands = append(plan.Commands, PlannedCommand{
			Dir:  in.sourcePath,
			Args: []string{"rebase", targetHEAD},
		})
		plan.Commands = append(plan.Commands, PlannedCommand{
			Dir:  in.targetPath,
			Args: []string{"merge", "--ff-only", in.branch},
		})
	}

	if in.remove {
		plan.Commands = append(plan.Commands,
			PlannedCommand{Dir: in.mainRepo, Args: []string{"worktree", "remove", in.sourcePath}},
			PlannedCommand{Dir: in.mainRepo, Args: []string{"branch", "-D", in.branch}},
		)
	}

	return plan, nil
}

// displayPath shortens paths for CLI output consistently with doctest fixtures
// that build paths via filepath.Join (macOS /var vs /private/var).
func displayPath(p string) string {
	p = filepath.Clean(p)
	if strings.HasPrefix(p, "/private/var/") {
		p = "/var/" + strings.TrimPrefix(p, "/private/var/")
	}
	return pathfmt.Short(p)
}

func targetLabel(targetAbs string) string {
	branch, err := ReadBranch(targetAbs)
	if err != nil || branch == "" || branch == "HEAD" {
		return filepath.Base(targetAbs)
	}
	return branch
}

func plannedCommandComment(cmd PlannedCommand, plan MergeBackPlan) string {
	if len(cmd.Args) == 0 {
		return ""
	}
	switch cmd.Args[0] {
	case "fetch":
		return "# main: fetch upstream"
	case "merge":
		return fmt.Sprintf("# %s: fast forward", plan.TargetLabel)
	case "rebase":
		if len(cmd.Args) >= 2 && strings.Contains(cmd.Args[1], "/") {
			return fmt.Sprintf("# main: rebase onto %s", cmd.Args[1])
		}
		return fmt.Sprintf("# %s: rebase onto %s", plan.Branch, plan.TargetLabel)
	case "worktree":
		if len(cmd.Args) >= 2 && cmd.Args[1] == "remove" {
			return "# worktree: remove"
		}
	case "branch":
		if len(cmd.Args) >= 2 && cmd.Args[1] == "-D" {
			return "# worktree branch: drop"
		}
	}
	return ""
}

func formatPlannedCommandForDisplay(cmd PlannedCommand) string {
	dir := displayPath(cmd.Dir)
	args := append([]string(nil), cmd.Args...)
	if len(args) >= 3 && args[0] == "worktree" && args[1] == "remove" {
		args[2] = displayPath(args[2])
	}
	if len(args) >= 2 && args[0] == "rebase" {
		// Keep remote-tracking refs visible; hide raw commit SHAs.
		if !strings.Contains(args[1], "/") {
			args = args[:1]
		}
	}
	return fmt.Sprintf("git -C %s %s", dir, strings.Join(args, " "))
}

// WritePlannedCommandsDisplay writes indented comment + command lines for a plan.
func WritePlannedCommandsDisplay(b *strings.Builder, plan MergeBackPlan) {
	for _, cmd := range plan.Commands {
		if comment := plannedCommandComment(cmd, plan); comment != "" {
			fmt.Fprintf(b, "  %s\n", comment)
		}
		fmt.Fprintf(b, "  %s\n", formatPlannedCommandForDisplay(cmd))
	}
}

func printDryRun(result *MergeBackResult, plan MergeBackPlan, w io.Writer) (*MergeBackResult, error) {
	var b strings.Builder
	WritePlannedCommandsDisplay(&b, plan)
	fmt.Fprint(w, strings.TrimSuffix(b.String(), "\n"))
	result.Action = "dry-run"
	result.Message = "dry-run: planned commands listed"
	return result, nil
}

// executePlan runs the plan and returns how many conflict paths a repository's
// on-conflict resolver cleared along the way.
func executePlan(plan MergeBackPlan) (int, error) {
	resolved := 0
	for _, cmd := range plan.Commands {
		if cmd.Done {
			continue // already ran while the plan was decided
		}
		count, err := runPlannedCommandOpts(cmd, plan.Relation, plan.keepPaused)
		if err != nil {
			return resolved, err
		}
		resolved += count
	}
	return resolved, nil
}

// runPlannedCommand runs one planned git command and returns the number of
// conflicted paths a resolver cleared. Rebase commands go through
// rebasehook.Run so a repository that configures script/git/hooks/rebase/
// on-conflict can resolve its own generated-file conflicts; every other command
// is a plain git invocation.
func runPlannedCommand(cmd PlannedCommand, relation string) (int, error) {
	return runPlannedCommandOpts(cmd, relation, false)
}

// runPlannedCommandOpts is runPlannedCommand with the paused-rebase policy.
func runPlannedCommandOpts(cmd PlannedCommand, relation string, keepPaused bool) (int, error) {
	if len(cmd.Args) > 0 && cmd.Args[0] == "rebase" {
		return runPlannedRebaseOpts(cmd, relation, keepPaused)
	}
	fullArgs := append([]string{"-C", cmd.Dir}, cmd.Args...)
	logGitVerbose(fullArgs)
	gitCmd := exec.Command("git", fullArgs...)
	out, err := gitCmd.CombinedOutput()
	if err != nil {
		return 0, fmt.Errorf("git %s: %w\n%s", strings.Join(cmd.Args, " "), err, strings.TrimSpace(string(out)))
	}
	return 0, nil
}

// runPlannedRebase rebases cmd.Dir, letting the repository's on-conflict
// resolver clear conflicts. A rebase that still has unmerged paths after the
// resolver (or that has no resolver at all) keeps the previous contract: the
// rebase is aborted so the checkout is not left half-rewritten, and the caller
// sees a "rebase conflict:" error. A rebase that stops without conflicts cannot
// land either, so it is reported instead of being treated as success.
//
// Every failure path aborts a still-running rebase. A caller of a planned
// command gets either the replay or its original commits — never a checkout
// parked mid-replay that a later command would build on.
func runPlannedRebase(cmd PlannedCommand, relation string) (int, error) {
	return runPlannedRebaseOpts(cmd, relation, false)
}

// runPlannedRebaseOpts is runPlannedRebase with the paused-rebase policy. When
// keepPaused is set and the replay stopped on conflicts, the rebase is left in
// progress and reported as a paused outcome so an interactive caller can show
// the conflict set; the error is still non-nil so no caller mistakes it for a
// completed land.
func runPlannedRebaseOpts(cmd PlannedCommand, relation string, keepPaused bool) (int, error) {
	logGitVerbose(append([]string{"-C", cmd.Dir}, cmd.Args...))
	var output strings.Builder
	outcome, err := rebasehook.Run(context.Background(), rebasehook.Options{
		Dir:    cmd.Dir,
		Args:   cmd.Args,
		Stdout: &output,
		Stderr: &output,
	})
	if err != nil || outcome.Paused {
		if keepPaused && (err == nil || len(outcome.Conflicts) > 0) {
			// Leave the replay in progress: the caller offered a resolver.
			return 0, fmt.Errorf("rebase paused on %d conflicted path(s) in %s", len(outcome.Conflicts), cmd.Dir)
		}
		aborted := abortRebase(cmd.Dir)
		var reason error
		if err != nil {
			reason = err
		} else {
			reason = fmt.Errorf("rebase stopped before finishing (no conflicts)")
		}
		if (relation == "diverged" || relation == "main-sync") && len(outcome.Conflicts) > 0 {
			return 0, fmt.Errorf("rebase conflict (aborted, %s unchanged): %w\n%s", cmd.Dir, reason, strings.TrimSpace(output.String()))
		}
		if aborted {
			return 0, fmt.Errorf("git %s: %w (aborted, %s unchanged)\n%s", strings.Join(cmd.Args, " "), reason, cmd.Dir, strings.TrimSpace(output.String()))
		}
		return 0, fmt.Errorf("git %s: %w\n%s", strings.Join(cmd.Args, " "), reason, strings.TrimSpace(output.String()))
	}
	return outcome.Resolved, nil
}

// abortRebase removes a rebase left in progress by a failed attempt, restoring
// the checkout's commits and tree. Returns whether a rebase was actually
// running, so the caller can say honestly whether the checkout was restored.
func abortRebase(dir string) bool {
	if !rebasehook.InProgress(dir) {
		return false
	}
	abort := exec.Command("git", "-C", dir, "rebase", "--abort")
	return abort.Run() == nil
}

func prependCommands(plan MergeBackPlan, cmds []PlannedCommand) MergeBackPlan {
	if len(cmds) == 0 {
		return plan
	}
	out := make([]PlannedCommand, 0, len(cmds)+len(plan.Commands))
	out = append(out, cmds...)
	out = append(out, plan.Commands...)
	plan.Commands = out
	return plan
}

// prepareMainRemoteSync is MainSync as MergeBack uses it: refresh main, and
// hand back the commands to print. A dry-run learns the relation (and so the
// plan) without applying the replay. Returns an empty plan when no remote can be
// resolved; callers skip this when the source is already included in local main.
func prepareMainRemoteSync(mainRepo string, opts MergeBackOptions) ([]PlannedCommand, MainSyncResult, error) {
	policy := MainSyncPolicy{
		FetchTimeout: opts.FetchTimeout,
		FetchFailure: opts.FetchFailure,
		Disabled:     opts.NoFetch,
	}
	if opts.DryRun {
		result, err := planMainSync(mainRepo, policy)
		return result.Commands, result, err
	}
	result, err := MainSync(mainRepo, policy)
	return result.Commands, result, err
}
func executeRemove(plan MergeBackPlan, sourcePath, mainRepo, branch string) error {
	removeCmds := []PlannedCommand{
		{Dir: mainRepo, Args: []string{"worktree", "remove", sourcePath}},
	}
	if branch != "" && branch != "HEAD" {
		removeCmds = append(removeCmds, PlannedCommand{Dir: mainRepo, Args: []string{"branch", "-D", branch}})
	}
	for _, cmd := range removeCmds {
		if _, err := runPlannedCommand(cmd, plan.Relation); err != nil {
			return err
		}
	}
	return nil
}

func revParseCommit(dir, ref string) (string, error) {
	cmd := exec.Command("git", "-C", dir, "rev-parse", "--verify", ref)
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git rev-parse --verify %s: %w", ref, err)
	}
	return strings.TrimSpace(string(out)), nil
}

// countMerges counts merge commits in a rev-range.
func countMerges(dir, rng string) (int, error) {
	out, err := runGitOutput(dir, "rev-list", "--count", "--merges", rng)
	if err != nil {
		return 0, err
	}
	n, convErr := strconv.Atoi(strings.TrimSpace(out))
	if convErr != nil {
		return 0, fmt.Errorf("count merges in %s: %w", rng, convErr)
	}
	return n, nil
}

// runGitOutput runs git in dir and returns its stdout.
func runGitOutput(dir string, args ...string) (string, error) {
	fullArgs := append([]string{"-C", dir}, args...)
	logGitVerbose(fullArgs)
	cmd := exec.Command("git", fullArgs...)
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %v: %w", args, err)
	}
	return string(out), nil
}
