package worktree

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestRebaseSyncableAfterMainRewrite pins the verdict: a worktree that was
// fast-forwarded to the pre-rewrite main tip and carries no patch of its own is
// behind in content even though the commits diverge by hash. One with a commit
// of its own is not syncable — rebasing would keep it as new work, and adopting
// main would drop it.
func TestRebaseSyncableAfterMainRewrite(t *testing.T) {
	mainDir, wt, _ := setupRewrittenMainFixture(t)
	ok, err := RebaseSyncable(mainDir, "master", "topic/behind")
	if err != nil {
		t.Fatalf("RebaseSyncable: %v", err)
	}
	if !ok {
		t.Fatal("a worktree behind a rewritten main carries no patch of its own; want rebase-syncable")
	}

	own := filepath.Join(t.TempDir(), "wt-own")
	runGitT(t, mainDir, "worktree", "add", "-b", "topic/own", own, "master~2")
	writeFileT(t, filepath.Join(own, "own.txt"), "own\n")
	runGitT(t, own, "add", "own.txt")
	runGitT(t, own, "commit", "-m", "own work")

	ok, err = RebaseSyncable(mainDir, "master", "topic/own")
	if err != nil {
		t.Fatalf("RebaseSyncable(own): %v", err)
	}
	if ok {
		t.Fatal("a branch with a commit of its own must not be rebase-syncable")
	}
	_ = wt
}

// TestSyncLinkedRebaseSyncsRewrittenBehind pins the distribute: a worktree that
// is only behind a rewritten main is rebased onto main (no skip, no warning)
// and ends with main's commit and tree.
func TestSyncLinkedRebaseSyncsRewrittenBehind(t *testing.T) {
	mainDir, wt, _ := setupRewrittenMainFixture(t)
	// A second worktree with its own commit is a real divergence and stays skipped.
	own := filepath.Join(t.TempDir(), "wt-own")
	runGitT(t, mainDir, "worktree", "add", "-b", "topic/own", own, "master~2")
	writeFileT(t, filepath.Join(own, "own.txt"), "own\n")
	runGitT(t, own, "add", "own.txt")
	runGitT(t, own, "commit", "-m", "own work")
	ownHead := strings.TrimSpace(gitOutT(t, own, "rev-parse", "HEAD"))

	var events []SyncEvent
	summary, err := SyncLinked(mainDir, SyncOptions{OnEvent: func(ev SyncEvent) { events = append(events, ev) }})
	if err != nil {
		t.Fatalf("SyncLinked: %v", err)
	}
	if summary.IntoMain != 0 || summary.IntoWT != 1 || summary.Skipped != 1 {
		t.Fatalf("summary = %+v, want 0 into main, 1 into worktrees, 1 skipped (own patch)", summary)
	}
	mainHead := strings.TrimSpace(gitOutT(t, mainDir, "rev-parse", "HEAD"))
	if got := strings.TrimSpace(gitOutT(t, wt, "rev-parse", "HEAD")); got != mainHead {
		t.Fatalf("worktree head = %s, want main tip %s", got, mainHead)
	}
	if _, err := os.Stat(filepath.Join(wt, "upstream.txt")); err != nil {
		t.Fatalf("worktree did not receive the upstream commit: %v", err)
	}
	if got := strings.TrimSpace(gitOutT(t, own, "rev-parse", "HEAD")); got != ownHead {
		t.Fatalf("own-patch worktree moved: %s -> %s", ownHead, got)
	}
	foundRebased := false
	foundSkip := ""
	for _, ev := range events {
		if ev.Pass == SyncPassDistribute && ev.Branch == "topic/behind" {
			if !ev.Rebased {
				t.Fatalf("behind event should be marked Rebased: %+v", ev)
			}
			foundRebased = true
		}
		if ev.Skipped() && ev.Branch == "topic/own" {
			foundSkip = ev.SkipReason
		}
	}
	if !foundRebased {
		t.Fatalf("no distribute event for topic/behind: %+v", events)
	}
	if foundSkip != "diverged from main" {
		t.Fatalf("own-patch skip reason = %q, want diverged from main", foundSkip)
	}
}

// TestSyncLinkedRebaseSyncFromBehindOldMain covers the exact shape left by a
// fetch: the worktree was fast-forwarded to the old main tip (never its own
// work), main then committed more and was rebased onto its upstream.
func TestSyncLinkedRebaseSyncFromBehindOldMain(t *testing.T) {
	mainDir, wt, _ := setupRewrittenMainFixture(t)
	var rebased bool
	summary, err := SyncLinked(mainDir, SyncOptions{
		OnEvent: func(ev SyncEvent) {
			if ev.Pass == SyncPassDistribute && ev.Branch == "topic/behind" && ev.Rebased {
				rebased = true
			}
		},
	})
	if err != nil {
		t.Fatalf("SyncLinked: %v", err)
	}
	if summary.IntoWT != 1 || summary.Skipped != 0 {
		t.Fatalf("summary = %+v, want 1 into worktrees, 0 skipped", summary)
	}
	if !rebased {
		t.Fatal("expected a Rebased distribute event")
	}
	if got, want := strings.TrimSpace(gitOutT(t, wt, "rev-parse", "HEAD")), strings.TrimSpace(gitOutT(t, mainDir, "rev-parse", "HEAD")); got != want {
		t.Fatalf("worktree head %s != main %s", got, want)
	}
}

// setupRewrittenMainFixture builds main + a linked worktree at master~2 after
// main's own commits were replayed onto an upstream commit:
//
//	base — U1 — M1' — M2'   (master)
//	base — U1               (upstream)
//	base                    (topic/behind, created before the rewrite)
func setupRewrittenMainFixture(t *testing.T) (mainDir, wt, upstreamTip string) {
	t.Helper()
	mainDir = initTempRepo(t, "master")
	base := strings.TrimSpace(gitOutT(t, mainDir, "rev-parse", "HEAD"))

	// Main's own local commits (the ones the fetch will rewrite).
	writeFileT(t, filepath.Join(mainDir, "m1.txt"), "m1\n")
	runGitT(t, mainDir, "add", "m1.txt")
	runGitT(t, mainDir, "commit", "-m", "M1")
	// The worktree was fast-forwarded to the old main tip (M1) while main went
	// on to M2: it was strictly behind then, and only becomes "diverged" once
	// the rebase below gives M1 a new hash.
	wt = filepath.Join(t.TempDir(), "wt-behind")
	runGitT(t, mainDir, "worktree", "add", "-b", "topic/behind", wt, strings.TrimSpace(gitOutT(t, mainDir, "rev-parse", "HEAD")))
	writeFileT(t, filepath.Join(mainDir, "m2.txt"), "m2\n")
	runGitT(t, mainDir, "add", "m2.txt")
	runGitT(t, mainDir, "commit", "-m", "M2")

	// An upstream commit on top of the same base: MainSync replays M1/M2 onto it.
	runGitT(t, mainDir, "branch", "upstream", base)
	upDir := filepath.Join(t.TempDir(), "up")
	runGitT(t, mainDir, "worktree", "add", upDir, "upstream")
	writeFileT(t, filepath.Join(upDir, "upstream.txt"), "upstream\n")
	runGitT(t, upDir, "add", "upstream.txt")
	runGitT(t, upDir, "commit", "-m", "U1")
	upstreamTip = strings.TrimSpace(gitOutT(t, upDir, "rev-parse", "HEAD"))
	runGitT(t, mainDir, "worktree", "remove", upDir)
	runGitT(t, mainDir, "rebase", "upstream")
	return mainDir, wt, upstreamTip
}

func writeFileT(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
}

func gitOutT(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return string(out)
}
