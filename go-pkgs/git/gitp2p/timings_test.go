package gitp2p

import (
	"context"
	"strings"
	"testing"
)

// stringsTrim trims the whitespace git leaves around a hash.
func stringsTrim(s string) string { return strings.TrimSpace(s) }

// gitHeadTree is HEAD's tree id in dir.
func gitHeadTree(t *testing.T, dir string) string {
	t.Helper()
	return gitT(t, dir, "rev-parse", "HEAD^{tree}")
}

// TestSyncReportsStageTimings: a sync records how long each stage took, closed
// by a total that is at least the sum of the parts.
func TestSyncReportsStageTimings(t *testing.T) {
	local, remote := pair(t)
	writeFile(t, local, "mod.txt", "changed\n")

	up := &dirUploader{dir: remote}
	res, err := Sync(context.Background(), syncOpts(local, remote, up))
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	seen := map[string]struct{}{}
	var sum int64
	for _, tm := range res.Timings {
		if tm.Stage == "" {
			t.Fatal("a timing has no stage")
		}
		if tm.Ms < 0 {
			t.Fatalf("timing %s is negative: %d", tm.Stage, tm.Ms)
		}
		seen[tm.Stage] = struct{}{}
		if tm.Stage != "total" {
			sum += tm.Ms
		}
	}
	for _, want := range []string{"remote-facts", "local-facts", "bundle", "apply", "claim", "total"} {
		if _, ok := seen[want]; !ok {
			t.Fatalf("missing stage %q in %v", want, res.Timings)
		}
	}
	last := res.Timings[len(res.Timings)-1]
	if last.Stage != "total" {
		t.Fatalf("the last timing is %q, want total", last.Stage)
	}
	if last.Ms < sum {
		t.Fatalf("total %dms is less than the stages (%dms)", last.Ms, sum)
	}
}

// TestApplyTakesFactsTreeWhenConfirmed: the apply's safety gate accepts the
// facts snapshot when a stat-level check confirms the checkout did not move.
func TestApplyTakesFactsTreeWhenConfirmed(t *testing.T) {
	_, remote := pair(t)
	// The remote carries a change the client does not know about; the facts
	// snapshot names the same tree, so the gate can be taken from it.
	writeFile(t, remote, "mod.txt", "pod edit\n")

	facts, err := LocalFacts(remote, DefaultExcludes(), false)
	if err != nil {
		t.Fatal(err)
	}
	opts := ApplyOptions{Dir: remote, Ignored: DefaultExcludes(), Force: true}
	opts.ExpectedTree = facts.Tree
	opts.ExpectedDirty = facts.Dirty
	got, ok := opts.factsSnapshot(stringsTrim(gitHeadTree(t, remote)))
	if !ok {
		t.Fatal("the facts snapshot was not accepted although nothing moved")
	}
	if got.Tree != facts.Tree {
		t.Fatalf("facts tree = %s, want %s", got.Tree, facts.Tree)
	}
}

// TestApplyRejectsStaleFactsTree: a file changed after the facts call makes the
// stat-level check disagree, so the gate falls back to a full snapshot.
func TestApplyRejectsStaleFactsTree(t *testing.T) {
	remote := initRepo(t)
	writeFile(t, remote, "a.txt", "a\n")
	gitT(t, remote, "add", "-A")
	gitT(t, remote, "commit", "-q", "-m", "base")

	facts, err := LocalFacts(remote, DefaultExcludes(), false)
	if err != nil {
		t.Fatal(err)
	}
	// Facts said clean; then someone edits.
	writeFile(t, remote, "a.txt", "edited later\n")
	opts := ApplyOptions{Dir: remote, Ignored: DefaultExcludes()}
	opts.ExpectedTree = facts.Tree
	opts.ExpectedDirty = facts.Dirty
	if _, ok := opts.factsSnapshot(stringsTrim(gitHeadTree(t, remote))); ok {
		t.Fatal("a stale facts tree was accepted")
	}
}
