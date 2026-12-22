package gitp2p

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeFile creates or overwrites a file under dir.
func writeFile(t *testing.T, dir, name, content string) {
	t.Helper()
	full := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func statusPorcelain(t *testing.T, dir string) string {
	t.Helper()
	out, err := gitOutput(dir, "status", "--porcelain")
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	return strings.TrimSpace(out)
}

// probeDir is the in-process stand-in for the /facts endpoint: it runs the very
// same ServerFacts the server runs.
func probeDir(t *testing.T, dir string, req FactsRequest) Facts {
	t.Helper()
	f, err := ServerFacts(dir, req)
	if err != nil {
		t.Fatalf("facts %s: %v", dir, err)
	}
	return f
}

// fakeFacts answers like the /facts endpoint would, on this machine.
type fakeFacts struct{ dir string }

func (p fakeFacts) Facts(ctx context.Context, remotePath string, req FactsRequest) (Facts, error) {
	// Mirror the endpoint: a path that is not a checkout yet answers with its
	// state instead of failing, which is what drives initialisation.
	if state := PathState(p.dir); state != StatePathRepo {
		return Facts{Path: p.dir, State: state}, nil
	}
	return ServerFacts(p.dir, req)
}

// localFetcher fetches from a checkout on the same machine; the real transport
// is the authenticated git bridge, which behaves the same way.
type localFetcher struct{ dir string }

func (f localFetcher) Fetch(ctx context.Context, remotePath, sha, dstDir string) error {
	_, err := gitOutput(dstDir, "fetch", "--quiet", f.dir, sha)
	return err
}

// dirUploader applies the bundle to a checkout on the same machine through the
// same ApplyBundle the server uses.
type dirUploader struct {
	dir   string
	calls int
	last  SyncRequest
	// steps records the apply's step events when a test wants to see them.
	steps []string
}

func (u *dirUploader) UploadSync(ctx context.Context, req SyncRequest, bundle []byte) (SyncResponse, error) {
	u.calls++
	u.last = req
	f, err := os.CreateTemp("", "gitp2p-test-*.bundle")
	if err != nil {
		return SyncResponse{}, err
	}
	name := f.Name()
	defer os.Remove(name)
	if _, err := f.Write(bundle); err != nil {
		f.Close()
		return SyncResponse{}, err
	}
	if err := f.Close(); err != nil {
		return SyncResponse{}, err
	}
	res, err := ApplyBundle(ApplyOptions{
		Dir:        u.dir,
		User:       req.User,
		Source:     req.Source,
		OwnerID:    req.OwnerID,
		Host:       req.Host,
		BundlePath: name,
		Target:     req.Target,
		Snapshot:   req.Snapshot,
		Ignored:    req.Ignored,
		Force:      req.Force,
		OnStep: func(name string, _ map[string]any) {
			u.steps = append(u.steps, name)
		},
	})
	if err != nil {
		return SyncResponse{}, err
	}
	return SyncResponse{
		Action: res.Action, HeadBefore: res.HeadBefore, HeadAfter: res.HeadAfter,
		TreeAfter: res.TreeAfter, Paths: res.Paths, Ms: res.Ms,
		Forced: res.Forced, Backup: res.Backup, Discarded: res.Discarded,
	}, nil
}

// dirClaimer is the in-process stand-in for the /claim endpoint: the same
// ownership check and record, on this machine's filesystem.
type dirClaimer struct {
	dir   string
	calls int
	last  Owner
}

func (c *dirClaimer) Claim(ctx context.Context, repo string, owner Owner) error {
	c.calls++
	c.last = owner
	gitDir, err := AbsGitDir(c.dir)
	if err != nil {
		return err
	}
	if err := CheckOwner(gitDir, c.dir, owner); err != nil {
		return err
	}
	return WriteOwner(gitDir, owner)
}

// pair creates a local checkout and a clone standing in for the remote.
func pair(t *testing.T) (local, remote string) {
	t.Helper()
	local = initRepo(t)
	writeFile(t, local, "keep.txt", "keep\n")
	writeFile(t, local, "mod.txt", "one\n")
	writeFile(t, local, "gone.txt", "bye\n")
	gitT(t, local, "add", "-A")
	gitT(t, local, "commit", "-q", "-m", "files")

	remote = filepath.Join(t.TempDir(), "remote")
	gitT(t, local, "clone", "-q", local, remote)
	gitT(t, remote, "config", "user.email", "t@example.com")
	gitT(t, remote, "config", "user.name", "t")
	gitT(t, remote, "config", "core.hooksPath", filepath.Join(t.TempDir()))
	return local, remote
}

func syncOpts(local, remote string, up *dirUploader) SyncOptions {
	return SyncOptions{
		Local:    local,
		Remote:   remote,
		Facts:    fakeFacts{dir: remote},
		Fetcher:  localFetcher{dir: remote},
		Uploader: up,
	}
}

func TestSyncNoopWhenContentMatches(t *testing.T) {
	local, remote := pair(t)
	// The same edit on both sides: histories match, contents match, both dirty.
	writeFile(t, local, "mod.txt", "two\n")
	writeFile(t, remote, "mod.txt", "two\n")

	up := &dirUploader{dir: remote}
	res, err := Sync(context.Background(), syncOpts(local, remote, up))
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if !res.Noop || res.Action != "noop" {
		t.Fatalf("action = %q noop = %v, want noop", res.Action, res.Noop)
	}
	if up.calls != 0 {
		t.Fatalf("uploader called %d times, want 0", up.calls)
	}
	if res.Local.Dirty == 0 {
		t.Fatal("expected the fixture to be dirty on both sides")
	}
}

func TestSyncTransfersFilesAndKeepsStatusParity(t *testing.T) {
	local, remote := pair(t)
	writeFile(t, local, "mod.txt", "changed\n")
	writeFile(t, local, "new.txt", "brand new\n")
	os.Remove(filepath.Join(local, "gone.txt"))

	up := &dirUploader{dir: remote}
	res, err := Sync(context.Background(), syncOpts(local, remote, up))
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if res.Action != "files" {
		t.Fatalf("action = %q, want files", res.Action)
	}
	if got, want := statusPorcelain(t, remote), statusPorcelain(t, local); got != want {
		t.Fatalf("remote status:\n%s\nwant:\n%s", got, want)
	}
	if got, want := probeDir(t, remote, FactsRequest{}).Tree, probeDir(t, local, FactsRequest{}).Tree; got != want {
		t.Fatalf("tree mismatch: remote %s local %s", got, want)
	}
}

func TestSyncFastForwardsCommits(t *testing.T) {
	local, remote := pair(t)
	commit(t, local, "second")
	commit(t, local, "third")
	writeFile(t, local, "mod.txt", "after commits\n")

	up := &dirUploader{dir: remote}
	res, err := Sync(context.Background(), syncOpts(local, remote, up))
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if res.State != StateAhead || res.Action != "ff+files" {
		t.Fatalf("state/action = %s/%s, want ahead/ff+files", res.State, res.Action)
	}
	if got, want := strings.TrimSpace(gitT(t, remote, "rev-parse", "HEAD")), strings.TrimSpace(gitT(t, local, "rev-parse", "HEAD")); got != want {
		t.Fatalf("remote HEAD %s want %s", got, want)
	}
	if got, want := statusPorcelain(t, remote), statusPorcelain(t, local); got != want {
		t.Fatalf("remote status:\n%s\nwant:\n%s", got, want)
	}
}

func TestSyncPointerOnlyWhenTreesMatch(t *testing.T) {
	local, remote := pair(t)
	commit(t, local, "second") // local ahead, both working trees clean

	up := &dirUploader{dir: remote}
	res, err := Sync(context.Background(), syncOpts(local, remote, up))
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if res.Action != "ff" {
		t.Fatalf("action = %q, want ff", res.Action)
	}
	if got := statusPorcelain(t, remote); got != "" {
		t.Fatalf("remote is dirty after a pointer-only sync: %s", got)
	}
}

func TestSyncRefusesRemoteEdits(t *testing.T) {
	local, remote := pair(t)
	writeFile(t, local, "mod.txt", "local edit\n")
	writeFile(t, remote, "mod.txt", "a completely different remote edit\n")

	before := statusPorcelain(t, remote)
	up := &dirUploader{dir: remote}
	_, err := Sync(context.Background(), syncOpts(local, remote, up))
	if err == nil {
		t.Fatal("expected a conflict")
	}
	if _, ok := err.(*ConflictError); !ok {
		t.Fatalf("error = %T %v, want *ConflictError", err, err)
	}
	if up.calls != 0 {
		t.Fatal("uploader must not be called on a conflict")
	}
	if got := statusPorcelain(t, remote); got != before {
		t.Fatalf("remote changed despite the conflict:\nbefore:\n%s\nafter:\n%s", before, got)
	}
}

func TestSyncRefusesRemoteAhead(t *testing.T) {
	local, remote := pair(t)
	commit(t, remote, "remote only")

	up := &dirUploader{dir: remote}
	_, err := Sync(context.Background(), syncOpts(local, remote, up))
	if err == nil {
		t.Fatal("expected a conflict when the remote is ahead")
	}
	ce, ok := err.(*ConflictError)
	if !ok {
		t.Fatalf("error = %T %v, want *ConflictError", err, err)
	}
	if !strings.Contains(ce.Reason, "commit") {
		t.Fatalf("reason = %q", ce.Reason)
	}
}

func TestSyncRepeatIsNoop(t *testing.T) {
	local, remote := pair(t)
	writeFile(t, local, "mod.txt", "changed\n")

	up := &dirUploader{dir: remote}
	if _, err := Sync(context.Background(), syncOpts(local, remote, up)); err != nil {
		t.Fatalf("first sync: %v", err)
	}
	if up.calls != 1 {
		t.Fatalf("uploader calls = %d, want 1", up.calls)
	}
	// The remote is dirty now, but it is dirty *with our own content*: the
	// last-sync marker must turn the second run into a no-op.
	res, err := Sync(context.Background(), syncOpts(local, remote, up))
	if err != nil {
		t.Fatalf("second sync: %v", err)
	}
	if !res.Noop {
		t.Fatalf("second run action = %q, want noop", res.Action)
	}
	if up.calls != 1 {
		t.Fatalf("uploader calls = %d after the no-op, want 1", up.calls)
	}
}

func TestSyncRefusesEditsMadeAfterOurOwnSync(t *testing.T) {
	local, remote := pair(t)
	writeFile(t, local, "mod.txt", "pushed\n")
	up := &dirUploader{dir: remote}
	if _, err := Sync(context.Background(), syncOpts(local, remote, up)); err != nil {
		t.Fatalf("first sync: %v", err)
	}
	// Someone edits the remote by hand: the marker no longer matches.
	writeFile(t, remote, "mod.txt", "hand edited on the pod\n")
	writeFile(t, local, "mod.txt", "pushed twice\n")

	_, err := Sync(context.Background(), syncOpts(local, remote, up))
	if err == nil {
		t.Fatal("expected a conflict after a manual remote edit")
	}
	if _, ok := err.(*ConflictError); !ok {
		t.Fatalf("error = %T %v, want *ConflictError", err, err)
	}
}

func TestSyncLeavesLocalRepoUntouched(t *testing.T) {
	local, remote := pair(t)
	writeFile(t, local, "mod.txt", "changed\n")
	writeFile(t, local, "new.txt", "new\n")

	beforeStatus := statusPorcelain(t, local)
	beforeRefs := gitT(t, local, "for-each-ref")
	beforeIndex := gitT(t, local, "diff", "--cached", "--name-only")

	up := &dirUploader{dir: remote}
	if _, err := Sync(context.Background(), syncOpts(local, remote, up)); err != nil {
		t.Fatalf("Sync: %v", err)
	}

	if got := statusPorcelain(t, local); got != beforeStatus {
		t.Fatalf("local status changed:\nbefore:\n%s\nafter:\n%s", beforeStatus, got)
	}
	if got := gitT(t, local, "for-each-ref"); got != beforeRefs {
		t.Fatalf("local refs changed:\nbefore:\n%s\nafter:\n%s", beforeRefs, got)
	}
	if got := gitT(t, local, "diff", "--cached", "--name-only"); got != beforeIndex {
		t.Fatalf("local index changed (staged: %q, was %q)", got, beforeIndex)
	}
}

func TestSyncDryRunSendsNothing(t *testing.T) {
	local, remote := pair(t)
	writeFile(t, local, "mod.txt", "changed\n")
	before := statusPorcelain(t, remote)

	up := &dirUploader{dir: remote}
	opts := syncOpts(local, remote, up)
	opts.DryRun = true
	res, err := Sync(context.Background(), opts)
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if up.calls != 0 {
		t.Fatal("dry-run must not upload")
	}
	if res.Bytes <= 0 {
		t.Fatalf("dry-run should report the payload size, got %d", res.Bytes)
	}
	if got := statusPorcelain(t, remote); got != before {
		t.Fatalf("remote changed during dry-run: %q", got)
	}
}

func TestSyncExcludesHeavyPaths(t *testing.T) {
	local, remote := pair(t)
	writeFile(t, local, "artifacts/big.bin", strings.Repeat("x", 4<<20))
	writeFile(t, local, "mod.txt", "small change\n")

	up := &dirUploader{dir: remote}
	res, err := Sync(context.Background(), syncOpts(local, remote, up))
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if res.Bytes > 1<<20 {
		t.Fatalf("payload %d bytes, expected the excluded 4 MiB artifact to stay out", res.Bytes)
	}
	if _, err := os.Stat(filepath.Join(remote, "artifacts/big.bin")); err == nil {
		t.Fatal("excluded artifact was transferred to the remote")
	}
}

// TestCleanCheckoutWithExcludedDirsIsNotDirty is the regression guard for the
// bug that made a checkout containing artifacts/ look modified: the HEAD tree
// used for the comparison must be filtered with the same excludes.
func TestCleanCheckoutWithExcludedDirsIsNotDirty(t *testing.T) {
	dir := initRepo(t)
	writeFile(t, dir, "artifacts/build.bin", "binary")
	writeFile(t, dir, ".build/cache.bin", "cache")

	snap, err := TakeSnapshot(dir, SnapshotOptions{})
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if snap.Dirty != 0 {
		t.Fatalf("dirty = %d, want 0 (only excluded paths changed)", snap.Dirty)
	}
	headT, err := SnapshotTree(dir, "HEAD", nil)
	if err != nil {
		t.Fatalf("head tree: %v", err)
	}
	if snap.Tree != headT {
		t.Fatalf("clean checkout looks modified: snapshot %s vs HEAD %s", snap.Tree, headT)
	}
}

// TestSyncToleratesExcludedDirsOnRemote covers the same case through a sync: the
// remote holds build outputs, which must neither block the sync nor be removed.
func TestSyncToleratesExcludedDirsOnRemote(t *testing.T) {
	local, remote := pair(t)
	writeFile(t, remote, "artifacts/build.bin", strings.Repeat("x", 2048))
	writeFile(t, local, "mod.txt", "changed\n")

	up := &dirUploader{dir: remote}
	if _, err := Sync(context.Background(), syncOpts(local, remote, up)); err != nil {
		t.Fatalf("sync refused a remote that only has excluded build output: %v", err)
	}
	if _, err := os.Stat(filepath.Join(remote, "artifacts/build.bin")); err != nil {
		t.Fatal("the excluded build output was removed from the remote")
	}
	// Excluded paths stay visible to `git status` on both sides, so compare the
	// tracked-file state only.
	if got, want := withoutExcluded(statusPorcelain(t, remote)), withoutExcluded(statusPorcelain(t, local)); got != want {
		t.Fatalf("remote status:\n%s\nwant:\n%s", got, want)
	}
}

// withoutExcluded drops status lines for build outputs, which a sync never moves
// and which therefore may legitimately differ between the two checkouts.
func withoutExcluded(porcelain string) string {
	var kept []string
	for _, line := range strings.Split(porcelain, "\n") {
		if strings.Contains(line, "artifacts/") || strings.Contains(line, ".build/") {
			continue
		}
		kept = append(kept, line)
	}
	return strings.TrimSpace(strings.Join(kept, "\n"))
}

// TestServerFactsMatchesLocalSnapshot checks that the facts endpoint and the
// local snapshot agree on the same exclusion set: that equality is what makes
// two checkouts comparable at all.
func TestServerFactsMatchesLocalSnapshot(t *testing.T) {
	dir := initRepo(t)
	writeFile(t, dir, "tracked.txt", "keep\n")
	gitT(t, dir, "add", "-A")
	gitT(t, dir, "commit", "-q", "-m", "tracked")
	writeFile(t, dir, "artifacts/build.bin", "binary")
	writeFile(t, dir, ".build/cache.bin", "cache")
	writeFile(t, dir, "modified.txt", "new file\n")
	writeFile(t, dir, "tracked.txt", "changed\n")

	want, err := TakeSnapshot(dir, SnapshotOptions{})
	if err != nil {
		t.Fatalf("local snapshot: %v", err)
	}
	got := probeDir(t, dir, FactsRequest{Ignored: mustIgnored(t, dir), Mode: IgnoreUnion})
	if got.Tree != want.Tree {
		t.Fatalf("facts tree %s != local snapshot %s", got.Tree, want.Tree)
	}
	if got.Head != want.Head {
		t.Fatalf("head = %s want %s", got.Head, want.Head)
	}
	if got.Dirty != want.Dirty {
		t.Fatalf("paths = %d want %d", got.Dirty, want.Dirty)
	}
	if got.Tree == got.HeadTree {
		t.Fatal("fixture is not dirty; the test would prove nothing")
	}
	if len(got.Changes) != want.Dirty {
		t.Fatalf("changes = %d, want %d", len(got.Changes), want.Dirty)
	}
	if len(got.EffectiveIgnored) == 0 {
		t.Fatal("effective ignored set is empty")
	}
}

func mustIgnored(t *testing.T, dir string) []string {
	t.Helper()
	ignored, err := Ignored(dir)
	if err != nil {
		t.Fatalf("ignored: %v", err)
	}
	return ignored
}

// TestSyncRemovesFileItCreatedEarlier guards the case where a file shipped by a
// previous sync is deleted locally: it is untracked on the remote, so read-tree
// alone would leave it behind and the two checkouts would never match again.
func TestSyncRemovesFileItCreatedEarlier(t *testing.T) {
	local, remote := pair(t)
	writeFile(t, local, "ephemeral.txt", "first\n")
	writeFile(t, local, "mod.txt", "one\n")

	up := &dirUploader{dir: remote}
	if _, err := Sync(context.Background(), syncOpts(local, remote, up)); err != nil {
		t.Fatalf("first sync: %v", err)
	}
	if _, err := os.Stat(filepath.Join(remote, "ephemeral.txt")); err != nil {
		t.Fatalf("first sync did not deliver the file: %v", err)
	}

	// Now delete it locally and sync again.
	if err := os.Remove(filepath.Join(local, "ephemeral.txt")); err != nil {
		t.Fatal(err)
	}
	res, err := Sync(context.Background(), syncOpts(local, remote, up))
	if err != nil {
		t.Fatalf("second sync: %v", err)
	}
	if res.Noop {
		t.Fatal("the second sync should have work to do")
	}
	if _, err := os.Stat(filepath.Join(remote, "ephemeral.txt")); err == nil {
		t.Fatal("the stale file is still on the remote")
	}
	if got, want := statusPorcelain(t, remote), statusPorcelain(t, local); got != want {
		t.Fatalf("remote status:\n%s\nwant:\n%s", got, want)
	}
	if got, want := probeDir(t, remote, FactsRequest{}).Tree, probeDir(t, local, FactsRequest{}).Tree; got != want {
		t.Fatalf("trees still differ: %s vs %s", got, want)
	}
}

// TestSyncEmitsFetchingStage: when the remote has commits this machine lacks, the
// caller is told the history is about to travel before it starts — a big
// repository takes minutes over the wire, and silence reads as a hang.
func TestSyncEmitsFetchingStage(t *testing.T) {
	local, remote := pair(t)
	// A commit only the remote has: the objects have to be fetched.
	writeFile(t, remote, "remote-only.txt", "r\n")
	gitT(t, remote, "add", "-A")
	gitT(t, remote, "commit", "-q", "-m", "remote work")

	up := &dirUploader{dir: remote}
	opts := syncOpts(local, remote, up)
	opts.Force = true
	var stages []string
	opts.OnStage = func(name string, _ SyncResult) { stages = append(stages, name) }
	if _, err := Sync(context.Background(), opts); err != nil {
		t.Fatalf("sync: %v", err)
	}
	fetching, classified := -1, -1
	for i, name := range stages {
		switch name {
		case "fetching":
			if fetching < 0 {
				fetching = i
			}
		case "classified":
			if classified < 0 {
				classified = i
			}
		}
	}
	if fetching < 0 {
		t.Fatalf("no fetching stage in %v", stages)
	}
	if classified >= 0 && fetching > classified {
		t.Fatalf("fetching came after classified: %v", stages)
	}

	// Nothing to fetch: two identical checkouts say so and never announce a fetch.
	local2, remote2 := pair(t)
	up2 := &dirUploader{dir: remote2}
	opts2 := syncOpts(local2, remote2, up2)
	opts2.OnStage = func(name string, _ SyncResult) { stages = append(stages, name) }
	stages = nil
	if _, err := Sync(context.Background(), opts2); err != nil {
		t.Fatalf("sync: %v", err)
	}
	for _, name := range stages {
		if name == "fetching" {
			t.Fatalf("a no-op sync announced a fetch: %v", stages)
		}
	}
}
