package merge

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Sync's contract has one property that everything else hangs from: after a
// diverged merge, the tip it reports is the only commit that can be pushed to the
// target branch. Pushing the pre-merge commit is rejected, which is why the
// caller must publish Result.Tip and not its own remembered HEAD.

type repo struct {
	t    *testing.T
	dir  string
	bare string
}

func newRepo(t *testing.T) *repo {
	t.Helper()
	root := t.TempDir()
	bare := filepath.Join(root, "origin.git")
	g := func(dir string, args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	g(root, "init", "--quiet", "--bare", bare)
	dir := filepath.Join(root, "work")
	g(root, "clone", "--quiet", bare, dir)
	g(dir, "config", "user.email", "t@example.com")
	g(dir, "config", "user.name", "t")
	g(dir, "config", "core.hooksPath", os.DevNull)
	g(dir, "checkout", "-q", "-b", "master")
	writeFile(t, filepath.Join(dir, "README.md"), "# kb\n")
	g(dir, "add", "-A")
	g(dir, "commit", "-qm", "init")
	g(dir, "push", "-q", "origin", "HEAD:master")
	return &repo{t: t, dir: dir, bare: bare}
}

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (r *repo) git(args ...string) string {
	r.t.Helper()
	cmd := exec.Command("git", append([]string{"-C", r.dir}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (r *repo) remoteMaster() string {
	r.t.Helper()
	cmd := exec.Command("git", "-C", r.bare, "rev-parse", "master")
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.t.Fatalf("bare rev-parse: %v\n%s", err, out)
	}
	return strings.TrimSpace(string(out))
}

// peer clones the remote, commits, and pushes, standing in for another Marcus
// instance that published while this checkout was idle.
func (r *repo) peer(path, body, message string) {
	r.t.Helper()
	dir := filepath.Join(filepath.Dir(r.dir), "peer")
	cmd := exec.Command("git", "clone", "--quiet", r.bare, dir)
	if out, err := cmd.CombinedOutput(); err != nil {
		r.t.Fatalf("clone peer: %v\n%s", err, out)
	}
	g := func(args ...string) {
		r.t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			r.t.Fatalf("peer git %v: %v\n%s", args, err, out)
		}
	}
	g("config", "user.email", "p@example.com")
	g("config", "user.name", "p")
	g("config", "core.hooksPath", os.DevNull)
	writeFile(r.t, filepath.Join(dir, filepath.FromSlash(path)), body)
	g("add", "-A")
	g("commit", "-qm", message)
	g("push", "-q", "origin", "HEAD:master")
}

func (r *repo) commit(path, body, message string) {
	r.t.Helper()
	writeFile(r.t, filepath.Join(r.dir, filepath.FromSlash(path)), body)
	r.git("add", "-A")
	r.git("commit", "-qm", message)
}

func TestSyncFastForwardsWithoutAMergeCommit(t *testing.T) {
	r := newRepo(t)
	r.peer("up.md", "# up\n", "upstream")
	before := r.git("rev-parse", "HEAD")

	res, err := Sync(context.Background(), Options{Dir: r.dir}, os.Stderr)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Synced {
		t.Fatal("expected a sync")
	}
	if res.MergeCommit != "" {
		t.Fatalf("fast-forward must not create a merge commit, got %s", res.MergeCommit)
	}
	if res.Tip != r.remoteMaster() {
		t.Fatalf("tip %s != remote master %s", res.Tip, r.remoteMaster())
	}
	if r.git("rev-parse", "HEAD") == before {
		t.Fatal("HEAD did not advance")
	}
	// A fast-forward leaves exactly one parent.
	if parents := strings.Fields(r.git("rev-list", "--parents", "-1", "HEAD")); len(parents) != 2 {
		t.Fatalf("expected a single-parent commit, got %v", parents)
	}
}

// Diverged, no conflict: a merge commit is created and the tip is what the target
// branch must be published to.
func TestSyncMergesDivergedWithoutConflict(t *testing.T) {
	r := newRepo(t)
	r.peer("up.md", "# up\n", "upstream")
	r.commit("local.md", "# local\n", "local")
	localBefore := r.git("rev-parse", "HEAD")

	res, err := Sync(context.Background(), Options{Dir: r.dir, Push: true, PublishForeign: true}, os.Stderr)
	if err != nil {
		t.Fatal(err)
	}
	if res.Incoming != 1 {
		t.Fatalf("incoming = %d, want 1", res.Incoming)
	}
	if res.Foreign != 1 {
		t.Fatalf("foreign = %d, want 1 (the local commit)", res.Foreign)
	}
	if res.MergeCommit == "" {
		t.Fatal("diverged histories need a merge commit")
	}
	if parents := strings.Fields(r.git("rev-list", "--parents", "-1", "HEAD")); len(parents) != 3 {
		t.Fatalf("merge commit must have two parents, got %v", parents)
	}
	if !res.Pushed {
		t.Fatal("expected the tip to be published")
	}
	if got := r.remoteMaster(); got != res.Tip {
		t.Fatalf("master = %s, want the reported tip %s", got, res.Tip)
	}
	// The invariant the caller relies on: the pre-merge commit is NOT publishable.
	if localBefore == res.Tip {
		t.Fatal("tip must be the merge commit, not the pre-merge commit")
	}
	cmd := exec.Command("git", "-C", r.dir, "merge-base", "--is-ancestor", res.Tip, "master")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("tip must be on local master: %v\n%s", err, out)
	}
}

// The pre-merge commit cannot fast-forward the target. This is the regression the
// old implementation shipped: it pushed the commit, not the merge.
func TestPreMergeCommitIsRejectedByTheTargetBranch(t *testing.T) {
	r := newRepo(t)
	r.peer("up.md", "# up\n", "upstream")
	r.commit("local.md", "# local\n", "local")
	preMerge := r.git("rev-parse", "HEAD")

	res, err := Sync(context.Background(), Options{Dir: r.dir}, os.Stderr)
	if err != nil {
		t.Fatal(err)
	}
	if res.Tip == preMerge {
		t.Fatal("fixture did not diverge; the test would assert nothing")
	}
	cmd := exec.Command("git", "-C", r.dir, "push", "origin", preMerge+":refs/heads/master")
	if out, perr := cmd.CombinedOutput(); perr == nil {
		t.Fatalf("pushing the pre-merge commit must be rejected, but it succeeded:\n%s", out)
	}
}

// A text conflict is handed to the resolver, which edits files only; Sync stages
// and commits afterwards.
func TestSyncResolvesTextConflict(t *testing.T) {
	r := newRepo(t)
	r.commit("INDEX.md", "# index\nboss\n", "index")
	r.git("push", "-q", "origin", "HEAD:master")
	r.peer("INDEX.md", "# index\npeer\n", "peer edit")
	r.commit("INDEX.md", "# index\nmine\n", "my edit")

	var got []Conflict
	resolver := func(_ context.Context, dir string, conflicts []Conflict) error {
		got = conflicts
		// Both lines survive: that is the KB rule for an index page.
		return os.WriteFile(filepath.Join(dir, "INDEX.md"), []byte("# index\nmine\npeer\n"), 0o644)
	}
	res, err := Sync(context.Background(), Options{Dir: r.dir, Push: true, PublishForeign: true, Resolve: resolver}, os.Stderr)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Path != "INDEX.md" {
		t.Fatalf("resolver got %+v", got)
	}
	if len(res.Resolved) != 1 || res.Resolved[0] != "INDEX.md" {
		t.Fatalf("resolved = %v", res.Resolved)
	}
	body, rerr := os.ReadFile(filepath.Join(r.dir, "INDEX.md"))
	if rerr != nil {
		t.Fatal(rerr)
	}
	if strings.Contains(string(body), "<<<<<<<") {
		t.Fatalf("conflict markers left behind:\n%s", body)
	}
	if !strings.Contains(string(body), "mine") || !strings.Contains(string(body), "peer") {
		t.Fatalf("both sides must survive:\n%s", body)
	}
	if r.remoteMaster() != res.Tip {
		t.Fatal("the resolved merge must be published")
	}
	if _, err := os.Stat(filepath.Join(r.dir, ".git", "MERGE_HEAD")); err == nil {
		t.Fatal("merge left in progress")
	}
}

// A resolver that does nothing must not leave the repository half merged.
func TestSyncAbortsWhenResolverLeavesConflicts(t *testing.T) {
	r := newRepo(t)
	r.commit("INDEX.md", "# index\nboss\n", "index")
	r.git("push", "-q", "origin", "HEAD:master")
	r.peer("INDEX.md", "# index\npeer\n", "peer edit")
	r.commit("INDEX.md", "# index\nmine\n", "my edit")
	before := r.git("rev-parse", "HEAD")
	remoteBefore := r.remoteMaster()

	noop := func(context.Context, string, []Conflict) error { return nil }
	_, err := Sync(context.Background(), Options{Dir: r.dir, Resolve: noop}, os.Stderr)
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("err = %v, want ErrConflict", err)
	}
	if got := r.git("rev-parse", "HEAD"); got != before {
		t.Fatalf("HEAD moved despite abort: %s != %s", got, before)
	}
	if r.remoteMaster() != remoteBefore {
		t.Fatal("remote must not move when resolution fails")
	}
	if _, serr := os.Stat(filepath.Join(r.dir, ".git", "MERGE_HEAD")); serr == nil {
		t.Fatal("merge left in progress after abort")
	}
}

func TestSyncWithoutResolverAborts(t *testing.T) {
	r := newRepo(t)
	r.commit("INDEX.md", "# index\nboss\n", "index")
	r.git("push", "-q", "origin", "HEAD:master")
	r.peer("INDEX.md", "# index\npeer\n", "peer edit")
	r.commit("INDEX.md", "# index\nmine\n", "my edit")

	_, err := Sync(context.Background(), Options{Dir: r.dir}, os.Stderr)
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("err = %v, want ErrConflict", err)
	}
	if _, serr := os.Stat(filepath.Join(r.dir, ".git", "MERGE_HEAD")); serr == nil {
		t.Fatal("merge left in progress")
	}
}

// The ordering rule: uncommitted changes that the incoming commit also touches
// make git refuse before it detects a conflict, so Sync must report the cause
// instead of pretending a resolver could help.
func TestSyncReportsDirtyOverlapInsteadOfConflict(t *testing.T) {
	r := newRepo(t)
	r.commit("INDEX.md", "# index\nboss\n", "index")
	r.git("push", "-q", "origin", "HEAD:master")
	r.peer("INDEX.md", "# index\npeer\n", "peer edit")
	// Uncommitted, and the incoming commit touches the same file.
	writeFile(t, filepath.Join(r.dir, "INDEX.md"), "# index\ndirty\n")

	resolverRan := false
	resolver := func(context.Context, string, []Conflict) error {
		resolverRan = true
		return nil
	}
	_, err := Sync(context.Background(), Options{Dir: r.dir, Resolve: resolver}, os.Stderr)
	if !errors.Is(err, ErrDirtyOverlap) {
		t.Fatalf("err = %v, want ErrDirtyOverlap", err)
	}
	if resolverRan {
		t.Fatal("resolver must not run when git refuses before conflict detection")
	}
	body, _ := os.ReadFile(filepath.Join(r.dir, "INDEX.md"))
	if string(body) != "# index\ndirty\n" {
		t.Fatalf("uncommitted work must be preserved, got %q", body)
	}
}

// Binary content cannot be merged textually: the resolver is not asked, and the
// local copy wins so publishing never replaces a file with an unusable blob.
func TestSyncResolvesBinaryConflictToLocalCopy(t *testing.T) {
	r := newRepo(t)
	binaryBody := string([]byte{0x00, 0x01, 0x02, 0x00, 0xff})
	r.commit("logo.png", binaryBody, "logo")
	r.git("push", "-q", "origin", "HEAD:master")
	r.peer("logo.png", string([]byte{0x00, 0x09, 0x09, 0x00}), "peer logo")
	r.commit("logo.png", string([]byte{0x00, 0x07, 0x07, 0x00}), "my logo")

	var asked []Conflict
	resolver := func(_ context.Context, _ string, conflicts []Conflict) error {
		asked = conflicts
		return nil
	}
	res, err := Sync(context.Background(), Options{Dir: r.dir, Resolve: resolver}, os.Stderr)
	if err != nil {
		t.Fatal(err)
	}
	if len(asked) != 0 {
		t.Fatalf("resolver must not be asked about binary content, got %+v", asked)
	}
	if len(res.Resolved) != 1 || res.Resolved[0] != "logo.png" {
		t.Fatalf("resolved = %v", res.Resolved)
	}
	body, _ := os.ReadFile(filepath.Join(r.dir, "logo.png"))
	if string(body) != string([]byte{0x00, 0x07, 0x07, 0x00}) {
		t.Fatalf("local copy must win, got %v", body)
	}
}

// A peer that pushes between our fetch and our push makes the target reject us;
// the retry must re-merge and publish the new tip.
//
// The race is induced with a pre-push hook rather than a timing guess: git runs it
// after our refspec is decided and before the ref is updated, which is exactly the
// window a second Marcus instance hits.
func TestSyncRetriesWhenRemoteMoves(t *testing.T) {
	r := newRepo(t)
	r.peer("up.md", "# up\n", "upstream")
	r.commit("local.md", "# local\n", "local")

	hooks := filepath.Join(filepath.Dir(r.dir), "hooks")
	if err := os.MkdirAll(hooks, 0o755); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(hooks, "fired")
	script := "#!/bin/sh\n" +
		"if [ ! -f " + marker + " ]; then\n" +
		"  touch " + marker + "\n" +
		"  " + filepath.Join(filepath.Dir(r.dir), "peer-push.sh") + "\n" +
		"fi\n"
	if err := os.WriteFile(filepath.Join(hooks, "pre-push"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	// The peer script commits on top of the remote master through a second clone.
	peerScript := "#!/bin/sh\nset -e\n" +
		"d=$(mktemp -d)\n" +
		"git clone --quiet " + r.bare + " \"$d\"\n" +
		"cd \"$d\"\n" +
		"git config user.email p@example.com\n" +
		"git config user.name p\n" +
		"git config core.hooksPath /dev/null\n" +
		"echo racing > raced.md\n" +
		"git add -A\n" +
		"git commit -qm raced\n" +
		"git push -q origin HEAD:master\n"
	if err := os.WriteFile(filepath.Join(filepath.Dir(r.dir), "peer-push.sh"), []byte(peerScript), 0o755); err != nil {
		t.Fatal(err)
	}
	r.git("config", "core.hooksPath", hooks)

	res, err := Sync(context.Background(), Options{
		Dir:            r.dir,
		Push:           true,
		PublishForeign: true,
		MaxAttempts:    3,
	}, os.Stderr)
	if err != nil {
		t.Fatal(err)
	}
	if res.Attempts != 2 {
		t.Fatalf("attempts = %d, want 2 (first push rejected, second succeeds)", res.Attempts)
	}
	if !res.Pushed {
		t.Fatal("expected a successful publish after the retry")
	}
	if got := r.remoteMaster(); got != res.Tip {
		t.Fatalf("master = %s, want the retried tip %s", got, res.Tip)
	}
	// The peer's commit must have been merged in, not discarded.
	if _, statErr := os.Stat(filepath.Join(r.dir, "raced.md")); statErr != nil {
		t.Fatalf("the racing commit must be merged in: %v", statErr)
	}
}

// PublishForeign=false keeps someone else's commits off the shared branch: the
// tree is still synchronised, only the publish is withheld.
func TestSyncWithholdsForeignCommitsWhenAsked(t *testing.T) {
	r := newRepo(t)
	r.peer("up.md", "# up\n", "upstream")
	r.commit("local.md", "# local\n", "local")
	remoteBefore := r.remoteMaster()

	res, err := Sync(context.Background(), Options{Dir: r.dir, Push: true, PublishForeign: false}, os.Stderr)
	if err != nil {
		t.Fatal(err)
	}
	if res.Pushed {
		t.Fatal("must not publish when foreign commits are withheld")
	}
	if r.remoteMaster() != remoteBefore {
		t.Fatal("remote moved despite withholding")
	}
	if res.Foreign != 1 {
		t.Fatalf("foreign = %d, want 1", res.Foreign)
	}
}

// Already up to date: nothing to do, and nothing is published.
func TestSyncNoopWhenUpToDate(t *testing.T) {
	r := newRepo(t)
	res, err := Sync(context.Background(), Options{Dir: r.dir}, os.Stderr)
	if err != nil {
		t.Fatal(err)
	}
	if res.Synced || res.Incoming != 0 || res.MergeCommit != "" {
		t.Fatalf("unexpected work: %+v", res)
	}
}

// --- IgnoreDirty -----------------------------------------------------------
//
// The KB hub collects dirt no automatic commit may stage: a binary asset, an
// unsent review-state file. Before Options.IgnoreDirty existed that dirt failed
// every sync with "commit or stash them", so the hub never reached the remote and
// readers silently stopped receiving new knowledge. These tests pin both halves:
// ignored dirt must not block, and everything else must still block.

// ignoredSet builds the filter a caller with a classifier passes: the paths it
// refuses to commit.
func ignoredSet(paths ...string) func(context.Context, string) ([]string, error) {
	return func(context.Context, string) ([]string, error) { return paths, nil }
}

// dirtyBinaryHub is the recurring real state: an untracked binary plus an unsent
// state file, neither of which any automatic commit may stage.
func dirtyBinaryHub(t *testing.T) *repo {
	t.Helper()
	r := newRepo(t)
	writeFile(t, filepath.Join(r.dir, "logo.png"), string([]byte{0x89, 'P', 'N', 'G', 0x00}))
	writeFile(t, filepath.Join(r.dir, "review-state", "1.json"), "{\"k\":1}\n")
	return r
}

func TestSyncIgnoresDirtyPathsTheCallerRefusesToCommit(t *testing.T) {
	r := dirtyBinaryHub(t)
	r.peer("up.md", "# up\n", "upstream")

	if _, err := Sync(context.Background(), Options{Dir: r.dir}, os.Stderr); !errors.Is(err, ErrDirtyWorktree) {
		t.Fatalf("without a filter the dirty hub must block, got %v", err)
	}

	res, err := Sync(context.Background(), Options{
		Dir:         r.dir,
		Push:        true,
		IgnoreDirty: ignoredSet("logo.png", "review-state/1.json"),
	}, os.Stderr)
	if err != nil {
		t.Fatalf("ignored dirt must not block the merge: %v", err)
	}
	if res.Incoming != 1 || res.Tip == "" {
		t.Fatalf("merge did not run: %+v", res)
	}
	if got := strings.Join(res.Ignored, ","); got != "logo.png,review-state/1.json" {
		t.Fatalf("Ignored = %q, want both paths reported", got)
	}
	if !res.Pushed || r.remoteMaster() != res.Tip {
		t.Fatalf("merged tip was not published: pushed=%v master=%s tip=%s",
			res.Pushed, r.remoteMaster(), res.Tip)
	}
	// The ignored files must still be on disk, uncommitted: "ignored" is not "staged".
	if _, statErr := os.Stat(filepath.Join(r.dir, "logo.png")); statErr != nil {
		t.Fatalf("ignored file was removed: %v", statErr)
	}
	if tracked := r.git("ls-tree", "-r", "--name-only", "HEAD"); strings.Contains(tracked, "logo.png") {
		t.Fatalf("ignored file must not be committed:\n%s", tracked)
	}
}

// A dirty path the incoming commits also touch is a real refusal, not a policy
// question: git aborts that merge itself. The filter must not launder it.
func TestSyncIgnoreDirtyDoesNotRelaxOverlap(t *testing.T) {
	r := newRepo(t)
	r.commit("INDEX.md", "# index\nboss\n", "index")
	r.git("push", "-q", "origin", "HEAD:master")
	r.peer("INDEX.md", "# index\npeer\n", "peer edit")
	writeFile(t, filepath.Join(r.dir, "INDEX.md"), "# index\ndirty\n")

	resolverRan := false
	resolver := func(context.Context, string, []Conflict) error {
		resolverRan = true
		return nil
	}
	_, err := Sync(context.Background(), Options{
		Dir:         r.dir,
		Resolve:     resolver,
		IgnoreDirty: ignoredSet("INDEX.md"),
	}, os.Stderr)
	if !errors.Is(err, ErrDirtyOverlap) {
		t.Fatalf("err = %v, want ErrDirtyOverlap even when ignored", err)
	}
	if resolverRan {
		t.Fatal("resolver must not run: git refuses before conflict detection")
	}
}

// A classifier that cannot answer must not widen the gate. Merging over dirt we
// failed to classify is worse than not merging.
func TestSyncIgnoreDirtyErrorFallsBackToStrict(t *testing.T) {
	r := dirtyBinaryHub(t)
	r.peer("up.md", "# up\n", "upstream")

	_, err := Sync(context.Background(), Options{
		Dir: r.dir,
		IgnoreDirty: func(context.Context, string) ([]string, error) {
			return nil, errors.New("classifier unavailable")
		},
	}, os.Stderr)
	if !errors.Is(err, ErrDirtyWorktree) {
		t.Fatalf("err = %v, want ErrDirtyWorktree when the filter fails", err)
	}
}

// Only the named paths are ignored; anything else still blocks, so the field
// cannot be used as "ignore everything".
func TestSyncIgnoreDirtyLeavesUnnamedPathsBlocking(t *testing.T) {
	r := dirtyBinaryHub(t)
	r.peer("up.md", "# up\n", "upstream")

	_, err := Sync(context.Background(), Options{
		Dir:         r.dir,
		IgnoreDirty: ignoredSet("logo.png"), // review-state/1.json is not named
	}, os.Stderr)
	if !errors.Is(err, ErrDirtyWorktree) {
		t.Fatalf("err = %v, want ErrDirtyWorktree for the unnamed path", err)
	}
}
