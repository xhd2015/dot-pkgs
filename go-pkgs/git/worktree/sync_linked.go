package worktree

import (
	"fmt"
	"strings"

	"github.com/xhd2015/gitops/git"
)

// This is the one implementation of the fast-forward bi-directional sync that
// wrk --sync and eluc's Code tab both run. It lives here rather than in either
// caller because a second copy drifts: the Code tab's copy was already missing
// the diverged-branch note that wrk had grown.

// SyncPass names which half of the sync produced an event.
type SyncPass int

const (
	// SyncPassHarvest moves a strictly-ahead worktree into main.
	SyncPassHarvest SyncPass = 1
	// SyncPassDistribute moves main into a strictly-behind worktree.
	SyncPassDistribute SyncPass = 2
)

// SyncEvent is one thing the sync did or declined to do. Callers format these;
// the sync itself writes nothing, so a CLI can colour them and a server can put
// them in an operation log.
type SyncEvent struct {
	Pass SyncPass
	// Branch is the worktree branch the event is about. Empty for a worktree
	// with no branch (detached) or a dead path.
	Branch string
	// Path is the affected worktree path, when one applies.
	Path string
	// Moved is how many commits moved, for a completed step.
	Moved int
	// SkipReason is set when the step was declined, e.g. "diverged from main".
	SkipReason string
	// Hint is a parenthesised follow-up for a skip, or empty.
	Hint string
}

// Skipped reports whether this event is a decline.
func (e SyncEvent) Skipped() bool { return e.SkipReason != "" }

// SyncSummary counts what the sync did, for a one-line result.
type SyncSummary struct {
	IntoMain int
	IntoWT   int
	Skipped  int
}

// SyncOptions configures SyncLinked.
type SyncOptions struct {
	// DryRun plans without moving anything: every event still reports what
	// would happen, and nothing is merged.
	DryRun bool
	// PretendMainAt compares against this ref instead of main's branch, so a
	// composition dry-run can describe a main tip that has not landed yet.
	PretendMainAt string
	// OnEvent receives each event in order. nil discards them.
	OnEvent func(SyncEvent)
}

// SyncLinked runs the FF-only two-pass sync between a main checkout and its
// linked named-branch worktrees.
//
// Pass 1 harvests each strictly-ahead worktree into main. Pass 2 distributes
// main into each strictly-behind one. Everything else is skipped with a reason:
// dead worktrees, detached HEADs, diverged branches, dirty checkouts, and
// worktrees whose harvest range still contains a WIP commit. A skip never aborts
// the pass — the caller reports it and carries on, because one unusable worktree
// must not block the rest.
func SyncLinked(mainRepo string, opts SyncOptions) (SyncSummary, error) {
	var summary SyncSummary
	emit := opts.OnEvent
	if emit == nil {
		emit = func(SyncEvent) {}
	}

	mainBranch, err := ReadBranch(mainRepo)
	if err != nil {
		return summary, err
	}
	if mainBranch == "" || mainBranch == "HEAD" {
		return summary, fmt.Errorf("main repository is in detached HEAD (not on a named branch)")
	}

	mainTipRef := mainBranch
	if opts.PretendMainAt != "" {
		mainTipRef = opts.PretendMainAt
	}

	linked, err := ListLinked(mainRepo)
	if err != nil {
		return summary, err
	}

	// One entry per path: a worktree warned about in pass 1 is not re-warned in
	// pass 2, so the summary counts distinct worktrees rather than attempts.
	skipped := map[string]struct{}{}
	skip := func(key string, ev SyncEvent) {
		if _, seen := skipped[key]; seen {
			return
		}
		skipped[key] = struct{}{}
		summary.Skipped++
		emit(ev)
	}

	if err := syncPass1(mainRepo, mainBranch, mainTipRef, linked, opts, skip, emit, &summary); err != nil {
		return summary, err
	}
	if err := syncPass2(mainRepo, mainBranch, mainTipRef, linked, skipped, opts, skip, emit, &summary); err != nil {
		return summary, err
	}
	return summary, nil
}

func syncPass1(
	mainRepo, mainBranch, mainTipRef string,
	linked []Entry,
	opts SyncOptions,
	skip func(string, SyncEvent),
	emit func(SyncEvent),
	summary *SyncSummary,
) error {
	for _, entry := range linked {
		key := syncEntryKey(entry)
		if IsDead(entry.Path) {
			skip(key, SyncEvent{Pass: SyncPassHarvest, Path: entry.Path, SkipReason: "dead worktree"})
			continue
		}
		if entry.Branch == "" {
			skip(key, SyncEvent{Pass: SyncPassHarvest, Path: entry.Path, SkipReason: "detached HEAD"})
			continue
		}

		ev := SyncEvent{Pass: SyncPassHarvest, Branch: entry.Branch, Path: entry.Path}

		cmp, err := git.CompareBranches(mainRepo, mainTipRef, entry.Branch)
		if err != nil {
			return err
		}
		switch cmp.Relation {
		case git.BranchRelationSame, git.BranchRelationBIsAncestorOfA:
			// Identical, or the worktree is behind: pass 1 has nothing to take.
			continue
		case git.BranchRelationDiverged:
			ev.SkipReason = "diverged from main"
			ev.Hint = DivergedAdoptHint(mainRepo, mainTipRef, entry.Branch)
			skip(key, ev)
			continue
		case git.BranchRelationAIsAncestorOfB:
			// main is an ancestor of the worktree: strictly ahead, harvestable.
		default:
			continue
		}

		if err := IsClean(mainRepo); err != nil {
			ev.SkipReason = "dirty main"
			skip(key, ev)
			continue
		}
		if short, subject, found, err := findFirstWipInRange(mainRepo, mainTipRef, entry.Branch); err != nil {
			return err
		} else if found {
			ev.SkipReason = fmt.Sprintf("wip commit in range (%s %s)", short, subject)
			skip(key, ev)
			continue
		}

		ev.Moved = cmp.CommitsAheadB
		if !opts.DryRun {
			if err := runGit(mainRepo, "merge", "--ff-only", "--quiet", entry.Branch); err != nil {
				return fmt.Errorf("git merge --ff-only %s: %w", entry.Branch, err)
			}
			// A real harvest moves main, so later comparisons must see it.
			mainTipRef = mainBranch
		}
		summary.IntoMain++
		emit(ev)
	}
	return nil
}

func syncPass2(
	mainRepo, mainBranch, mainTipRef string,
	linked []Entry,
	skipped map[string]struct{},
	opts SyncOptions,
	skip func(string, SyncEvent),
	emit func(SyncEvent),
	summary *SyncSummary,
) error {
	for _, entry := range linked {
		key := syncEntryKey(entry)
		if _, seen := skipped[key]; seen {
			continue
		}
		if IsDead(entry.Path) {
			skip(key, SyncEvent{Pass: SyncPassDistribute, Path: entry.Path, SkipReason: "dead worktree"})
			continue
		}
		if entry.Branch == "" {
			skip(key, SyncEvent{Pass: SyncPassDistribute, Path: entry.Path, SkipReason: "detached HEAD"})
			continue
		}

		ev := SyncEvent{Pass: SyncPassDistribute, Branch: entry.Branch, Path: entry.Path}

		cmp, err := git.CompareBranches(mainRepo, mainTipRef, entry.Branch)
		if err != nil {
			return err
		}
		switch cmp.Relation {
		case git.BranchRelationSame, git.BranchRelationAIsAncestorOfB:
			// Identical, or the worktree is still ahead: pass 2 has nothing to
			// distribute.
			continue
		case git.BranchRelationDiverged:
			ev.SkipReason = "diverged from main"
			ev.Hint = DivergedAdoptHint(mainRepo, mainTipRef, entry.Branch)
			skip(key, ev)
			continue
		case git.BranchRelationBIsAncestorOfA:
			// The worktree is an ancestor of main: strictly behind, distributable.
		default:
			continue
		}

		if err := IsClean(entry.Path); err != nil {
			ev.SkipReason = "dirty worktree"
			skip(key, ev)
			continue
		}

		ev.Moved = cmp.CommitsAheadA
		if !opts.DryRun {
			if err := runGit(entry.Path, "merge", "--ff-only", "--quiet", mainBranch); err != nil {
				return fmt.Errorf("git merge --ff-only %s: %w", mainBranch, err)
			}
		}
		summary.IntoWT++
		emit(ev)
	}
	return nil
}

func syncEntryKey(e Entry) string {
	if e.Path != "" {
		return e.Path
	}
	return e.Branch
}

// DivergedAdoptHint returns a trailing note for a diverged-branch skip when the
// branch contributes no patch of its own — every commit it carries is already
// in main under a different hash. That happens after an upstream rebase moved
// main's commits: the branch's content is identical to main's, but the hashes
// differ, so plain FF sync sees divergence.
//
// The note names the one command that fixes it. Adopting main's history is
// still the user's decision, so nothing here rewrites the branch.
func DivergedAdoptHint(mainRepo, mainTipRef, branch string) string {
	out, err := runGitOutput(mainRepo, "rev-list", "--right-only", "--cherry-pick", "--no-merges", "--count", mainTipRef+"..."+branch)
	if err != nil {
		return ""
	}
	if strings.TrimSpace(out) != "0" {
		// The branch has patches of its own: adoption would drop them.
		return ""
	}
	return " (patch-identical to main; run `wrk --merge-back` in it to adopt main's history)"
}

// findFirstWipInRange walks main..branch oldest-first and returns the first WIP
// commit's short hash and subject. A harvest that would land a WIP commit is
// skipped: those belong to whoever is still working on them.
func findFirstWipInRange(repo, mainBranch, wtBranch string) (short, subject string, found bool, err error) {
	out, err := runGitOutput(repo, "log", "--reverse", "--format=%H\t%s", mainBranch+".."+wtBranch)
	if err != nil {
		return "", "", false, fmt.Errorf("git log %s..%s: %w", mainBranch, wtBranch, err)
	}
	out = strings.TrimSpace(out)
	if out == "" {
		return "", "", false, nil
	}
	for _, line := range strings.Split(out, "\n") {
		hash, subj, ok := strings.Cut(line, "\t")
		if !ok {
			continue
		}
		if !IsWipSubject(subj) {
			continue
		}
		shortOut, err := runGitOutput(repo, "rev-parse", "--short=7", hash)
		if err != nil {
			if len(hash) >= 7 {
				return hash[:7], subj, true, nil
			}
			return hash, subj, true, nil
		}
		return strings.TrimSpace(shortOut), subj, true, nil
	}
	return "", "", false, nil
}

// IsWipSubject reports whether a commit subject marks work in progress. After
// trimming surrounding whitespace, it matches a case-insensitive prefix of any
// of "wip:", "wip(", "[wip]". Empty subjects and mid-string occurrences do not.
func IsWipSubject(subject string) bool {
	s := strings.ToLower(strings.TrimSpace(subject))
	if s == "" {
		return false
	}
	return strings.HasPrefix(s, "wip:") ||
		strings.HasPrefix(s, "wip(") ||
		strings.HasPrefix(s, "[wip]")
}
