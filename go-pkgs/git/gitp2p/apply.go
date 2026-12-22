package gitp2p

import (
	"fmt"
	"os"
	userpkg "os/user"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// ApplyOptions describes one incoming sync.
type ApplyOptions struct {
	// Dir is the checkout to update (a worktree, not a bare repo).
	Dir string
	// BundlePath is the uploaded bundle.
	BundlePath string
	// Target is the commit the checkout should end up on (the client's HEAD).
	Target string
	// Snapshot is a commit whose tree is the client's working tree.
	Snapshot string
	// Ignored is the effective exclusion set both sides used; the server must
	// apply exactly the same list or its snapshot would not match the client's.
	Ignored []string
	// MaxBundleBytes caps the payload (0 means no limit; the handler enforces
	// its own limit while reading the body).
	MaxBundleBytes int64
	// Force overwrites remote work that this machine never pushed. A backup is
	// taken first unless Backup is explicitly disabled.
	Force bool
	// NoBackup disables the backup even when Force is set (not recommended).
	NoBackup bool
	// Timeout bounds each git invocation (0 means DefaultGitTimeout).
	Timeout time.Duration
	// Source, OwnerID and Host identify the checkout that is applying. The claim
	// is recorded on the worktree so another checkout is refused next time.
	Source  string
	OwnerID string
	Host    string
	// User owns the checkout afterwards. The server applies as root, so without
	// this the working tree and the worktree's git dir (FETCH_HEAD, index, logs)
	// are left root-owned and the user cannot run git or edit a file there.
	User string
	// OnStep, when set, is called with each step of the apply as it happens, so
	// a streaming response can report progress while the work is still going.
	// The second argument carries the fields describing that step.
	OnStep func(name string, fields map[string]any)
	// ExpectedTree, ExpectedDirty and ExpectedPaths are what the caller's facts
	// call reported about this checkout a moment ago. When the working tree can
	// be confirmed unchanged by a stat-level check, the apply takes the safety
	// gate from them instead of snapshotting the whole tree again; otherwise it
	// falls back to a full snapshot, which is what it always did.
	ExpectedTree  string
	ExpectedDirty int
	ExpectedPaths []string
}

// onStep notifies the apply's step listener, when there is one.
func (o ApplyOptions) onStep(name string, fields map[string]any) {
	if o.OnStep != nil {
		o.OnStep(name, fields)
	}
}

// factsSnapshot rebuilds the caller's facts snapshot when a stat-level check
// confirms nothing moved since they were taken: the index still matches HEAD and
// the working tree has exactly the number of changed paths the facts reported.
// It reports false when the claim cannot be confirmed, in which case the caller
// takes a full snapshot as before.
func (o ApplyOptions) factsSnapshot(headTree string) (Snapshot, bool) {
	if o.ExpectedTree == "" {
		return Snapshot{}, false
	}
	// Settle the index first: a checkout our own apply refreshed is a stat-only
	// pass here.
	_, _ = gitIn(o, "update-index", "--refresh")
	if _, err := gitIn(o, "diff-index", "--quiet", "--cached", "HEAD"); err != nil {
		return Snapshot{}, false // something is staged: the facts answer is stale
	}
	changed, err := gitIn(o, "diff-files", "--name-only", "-z")
	if err != nil {
		return Snapshot{}, false
	}
	paths := splitNul(changed)
	if o.ExpectedTree == headTree {
		// Facts said the checkout was untouched (or carries only what a previous
		// sync applied, i.e. last-sync's tree). Confirm it has no changes at all.
		if len(paths) != 0 {
			return Snapshot{}, false
		}
		return Snapshot{Head: strings.TrimSpace(stringOr(gitIn(o, "rev-parse", "HEAD"))), Tree: o.ExpectedTree}, true
	}
	if o.ExpectedDirty != len(paths) {
		return Snapshot{}, false
	}
	snap := Snapshot{Tree: o.ExpectedTree, Dirty: o.ExpectedDirty}
	for _, p := range o.ExpectedPaths {
		snap.Paths = append(snap.Paths, Change{Path: p})
	}
	return snap, true
}

func splitNul(out string) []string {
	var paths []string
	for _, p := range strings.Split(out, "\x00") {
		if p != "" {
			paths = append(paths, p)
		}
	}
	return paths
}

// Discarded records what a forced sync destroyed, so it can be reported.
type Discarded struct {
	Commits int      `json:"commits"`
	Paths   []string `json:"paths,omitempty"`
	Files   []string `json:"files,omitempty"`
}

// ApplyResult reports what changed.
type ApplyResult struct {
	Action     string     `json:"action"`
	HeadBefore string     `json:"head_before"`
	HeadAfter  string     `json:"head_after"`
	TreeAfter  string     `json:"tree_after"`
	Paths      int        `json:"paths"`
	Ms         int64      `json:"ms"`
	Forced     bool       `json:"forced,omitempty"`
	Backup     *Backup    `json:"backup,omitempty"`
	Discarded  *Discarded `json:"discarded,omitempty"`
}

// ApplyBundle brings the checkout to the state described by target + snapshot.
//
// It refuses to touch anything unless the checkout's working tree is either
// unmodified relative to its own HEAD or identical to the snapshot recorded by
// the previous apply (refs/gitp2p/last-sync). That is what makes a repeated
// sync safe: the "dirt" left behind by the previous sync is recognised as ours.
// DefaultGitTimeout bounds one git command run while applying a sync: a stalled
// fetch or read-tree must fail instead of hanging the request forever.
const DefaultGitTimeout = 120 * time.Second

func ApplyBundle(o ApplyOptions) (ApplyResult, error) {
	start := time.Now()
	if o.Timeout <= 0 {
		o.Timeout = DefaultGitTimeout
	}
	var res ApplyResult
	if o.Dir == "" || o.BundlePath == "" || o.Target == "" || o.Snapshot == "" {
		return res, fmt.Errorf("apply: dir, bundle, target and snapshot are required")
	}
	if !isHexSHA(o.Target) || !isHexSHA(o.Snapshot) {
		return res, fmt.Errorf("apply: target and snapshot must be object ids")
	}
	if o.MaxBundleBytes > 0 {
		if fi, err := os.Stat(o.BundlePath); err == nil && fi.Size() > o.MaxBundleBytes {
			return res, fmt.Errorf("apply: bundle is %d bytes, over the %d byte limit", fi.Size(), o.MaxBundleBytes)
		}
	}

	// A linked worktree of an older gitp2p becomes a checkout of its own before
	// the sync touches it: its common config has core.bare=true, which forbids the
	// per-worktree settings a repository's own tooling may need.
	if converted, convErr := ensureMainCheckout(o.Dir); convErr != nil {
		return res, fmt.Errorf("apply: detach %s from its cache: %w", o.Dir, convErr)
	} else if converted && o.User != "" {
		// The conversion checked the tree out as the server's user (root).
		chownTree(o.Dir, o.User)
	}

	headBefore, err := gitIn(o, "rev-parse", "HEAD")
	if err != nil {
		return res, fmt.Errorf("apply: %s is not a git worktree: %w", o.Dir, err)
	}
	res.HeadBefore = strings.TrimSpace(headBefore)

	// --- safety gate: only overwrite what we are allowed to overwrite -------
	// HEAD with the same excludes applied: comparing an unfiltered HEAD tree
	// with a filtered snapshot would call every checkout "modified".
	headTreeVal, err := SnapshotTree(o.Dir, "HEAD", o.Ignored)
	if err != nil {
		return res, fmt.Errorf("apply: read HEAD tree: %w", err)
	}
	current, ok := o.factsSnapshot(headTreeVal)
	if !ok {
		current, err = TakeSnapshot(o.Dir, SnapshotOptions{Excludes: o.Ignored, IncludeIgnored: o.Force})
		if err != nil {
			return res, err
		}
	}
	lastSyncTree, _ := gitIn(o, "rev-parse", "-q", "--verify", "refs/gitp2p/last-sync^{tree}")
	lastSyncTree = strings.TrimSpace(lastSyncTree)
	remoteEdited := current.Tree != headTreeVal && (lastSyncTree == "" || current.Tree != lastSyncTree)
	if remoteEdited && !o.Force {
		return res, &ConflictError{
			Reason: fmt.Sprintf("remote has %d uncommitted path(s) this machine never pushed", current.Dirty),
			Detail: []string{"refusing to overwrite them; --force-match-local replaces them after a backup"},
			Kind:   "remote-edits",
		}
	}

	// --- bring the objects in ---------------------------------------------
	if _, err := gitIn(o, "bundle", "verify", o.BundlePath); err != nil {
		return res, fmt.Errorf("apply: verify bundle: %w", err)
	}
	if _, err := gitIn(o, "fetch", "--quiet", "--no-tags", o.BundlePath, "refs/gitp2p/snap"); err != nil {
		return res, fmt.Errorf("apply: fetch bundle: %w", err)
	}
	if _, err := gitIn(o, "cat-file", "-e", o.Snapshot+"^{commit}"); err != nil {
		return res, fmt.Errorf("apply: snapshot %s is not in the bundle", o.Snapshot)
	}
	if _, err := gitIn(o, "cat-file", "-e", o.Target+"^{commit}"); err != nil {
		return res, fmt.Errorf("apply: target %s is not in the bundle", o.Target)
	}

	// --- forced sync: leave a way back, and say what is being dropped -------
	if o.Force {
		res.Forced = true
		res.Discarded = &Discarded{}
		if res.HeadBefore != o.Target {
			if out, err := gitIn(o, "rev-list", "--count", o.Target+".."+res.HeadBefore); err == nil {
				fmt.Sscanf(strings.TrimSpace(out), "%d", &res.Discarded.Commits)
			}
		}
		for _, c := range current.Paths {
			res.Discarded.Paths = append(res.Discarded.Paths, c.Path)
		}
		// Files that only exist here: anything untracked the client's rules do
		// not exclude. Ignored files count, because a forced sync replaces this
		// checkout's ignore rules with the client's.
		if extra, extraErr := forceRemovals(o.Dir, o.Ignored); extraErr == nil {
			res.Discarded.Files = extra
		}
		o.onStep("discard", map[string]any{
			"commits": res.Discarded.Commits,
			"paths":   res.Discarded.Paths,
			"files":   res.Discarded.Files,
		})
		// A backup protects remote work, and the two kinds of work need two kinds
		// of protection. Commits only have to stay reachable — a branch at the old
		// HEAD is the whole backup and costs nothing. Uncommitted state needs a
		// snapshot of the working tree, and that is the expensive part (a whole
		// tree, even when one file changed), so it is taken only when there is
		// such state to protect. A diverged history has commits and nothing dirty:
		// it used to pay for the snapshot anyway.
		if !o.NoBackup {
			if res.Discarded.Commits > 0 {
				started := time.Now()
				branchBackup, branchErr := CreateCommitBackup(o.Dir, res.Discarded.Commits)
				if branchErr != nil {
					return res, fmt.Errorf("apply: refusing to force without a backup: %w", branchErr)
				}
				res.Backup = &branchBackup
				o.onStep("backup-branch", map[string]any{
					"branch":   branchBackup.Branch,
					"head":     branchBackup.Head,
					"commits":  branchBackup.Commits,
					"ms":       time.Since(started).Milliseconds(),
					"recovery": branchBackup.RecoveryLines(),
				})
			}
			if len(res.Discarded.Paths) > 0 || len(res.Discarded.Files) > 0 {
				started := time.Now()
				backup, backupErr := CreateBackup(o.Dir, o.Ignored)
				if backupErr != nil {
					return res, fmt.Errorf("apply: refusing to force without a backup: %w", backupErr)
				}
				res.Backup = &backup
				o.onStep("backup", map[string]any{
					"path":     backup.Path,
					"branch":   backup.Branch,
					"paths":    backup.Paths,
					"snapshot": backup.Snapshot,
					"ms":       time.Since(started).Milliseconds(),
					"recovery": backup.RecoveryLines(),
				})
			}
		}
	}

	// --- move the pointer (fast-forward only) ------------------------------
	action := "files"
	if res.HeadBefore != o.Target {
		if !o.Force {
			if _, err := gitIn(o, "merge-base", "--is-ancestor", res.HeadBefore, o.Target); err != nil {
				return res, &ConflictError{
					Reason: fmt.Sprintf("remote HEAD %s is not an ancestor of %s", short(res.HeadBefore), short(o.Target)),
					Kind:   "no-common-history",
				}
			}
		}
		if _, err := gitIn(o, "reset", "--hard", o.Target); err != nil {
			return res, fmt.Errorf("apply: reset: %w", err)
		}
		action = "ff"
	}

	if o.Force {
		// Files that only exist on the remote would keep the two checkouts
		// different. This has to happen before the snapshot is applied: after
		// read-tree the client's own new files are untracked too.
		extra, extraErr := forceRemovals(o.Dir, o.Ignored)
		if extraErr != nil {
			return res, extraErr
		}
		for _, p := range extra {
			full := filepath.Join(o.Dir, filepath.FromSlash(p))
			if err := os.Remove(full); err != nil && !os.IsNotExist(err) {
				return res, fmt.Errorf("apply: remove %s: %w", p, err)
			}
		}
	}

	// --- put the client's working tree in place ---------------------------
	// read-tree moves index + working tree to the snapshot without moving HEAD,
	// so `git status` afterwards reports exactly the client's uncommitted state.
	if _, err := gitIn(o, "read-tree", "-u", "--reset", o.Snapshot); err != nil {
		return res, fmt.Errorf("apply: read-tree snapshot: %w", err)
	}

	// The index now holds exactly the tree read-tree just checked out, so
	// write-tree answers "did the whole working tree land on the snapshot?"
	// (8 ms) instead of a second stat pass over twenty thousand files.
	tree, err := gitIn(o, "write-tree")
	if err != nil {
		return res, fmt.Errorf("apply: write-tree: %w", err)
	}
	tree = strings.TrimSpace(tree)
	wantTree, err := headTree(o.Dir, o.Snapshot)
	if err != nil {
		return res, fmt.Errorf("apply: read snapshot tree: %w", err)
	}
	if tree != wantTree {
		return res, fmt.Errorf("apply: result tree %s does not match the requested snapshot %s", tree, wantTree)
	}

	if _, err := gitIn(o, "reset", "-q"); err != nil {
		return res, fmt.Errorf("apply: unstage: %w", err)
	}
	if action == "ff" {
		action = "ff+files"
	}

	// Files this tool created on an earlier sync are untracked here, so
	// read-tree cannot know about them: remove the ones the new snapshot no
	// longer contains, or the two checkouts would keep differing forever.
	if err := dropStaleSnapshotFiles(o.Dir, o.Snapshot); err != nil {
		return res, err
	}

	// Refresh the checkout's index now: read-tree wrote every file and the index
	// within the same second, so git treats every entry as racily clean and the
	// next snapshot (here and in the facts call that follows) re-hashes the whole
	// working tree — 1.5 s on a 20k-file checkout instead of 0.2 s.
	_, _ = gitIn(o, "update-index", "--refresh")

	headAfter := strings.TrimSpace(stringOr(gitIn(o, "rev-parse", "HEAD")))
	changes, _, err := snapshotChanges(o.Dir, headAfter, tree, 0)
	if err != nil {
		return res, err
	}
	res.HeadAfter = headAfter
	res.TreeAfter = tree
	res.Paths = len(changes)
	res.Action = action

	// Remember what we applied, so the next sync recognises it as its own work
	// instead of refusing to overwrite "remote edits".
	if _, err := gitIn(o, "update-ref", "refs/gitp2p/last-sync", o.Snapshot); err != nil {
		return res, fmt.Errorf("apply: record last sync: %w", err)
	}
	res.Ms = time.Since(start).Milliseconds()
	o.onStep("applied", map[string]any{
		"action": res.Action,
		"head":   res.HeadAfter,
		"paths":  res.Paths,
		"ms":     res.Ms,
	})
	// The owner record goes in first: it is written as the server's user, and the
	// hand-back below (which chowns the .git tree) is what makes it the user's.
	recordOwner(o)
	handBackOwnership(o, res, changes)
	return res, nil
}

// recordOwner stamps the worktree with the checkout that just synced into it.
// Best effort: a checkout that refuses the write is not a reason to fail a sync
// that already landed.
func recordOwner(o ApplyOptions) {
	if o.Source == "" {
		return
	}
	gitDir, err := AbsGitDir(o.Dir)
	if err != nil {
		return
	}
	_ = WriteOwner(gitDir, Owner{Source: o.Source, OwnerID: o.OwnerID, Host: o.Host, User: o.User})
}

// handBackOwnership gives the checkout back to the user it belongs to. The apply
// itself ran as the server's user (root), so both the working tree and the
// per-worktree git dir would otherwise stay unwritable for them.
func handBackOwnership(o ApplyOptions, res ApplyResult, changes []Change) {
	if o.User == "" {
		return
	}
	// A fast-forward rewrote every file, so the whole tree needs the user's
	// ownership. A file-only apply wrote just the paths that differ, and walking
	// the other twenty thousand entries (a chown each) is the difference between
	// 0.4 s and 0.02 s on a large checkout.
	applied := appliedOwnershipPaths(changes, res.Discarded)
	if strings.HasPrefix(res.Action, "ff") || len(applied) == 0 {
		chownTree(o.Dir, o.User)
	} else {
		chownPaths(o.Dir, o.User, applied)
	}
	// The checkout is a repository of its own now: its .git lives in the target and
	// has to belong to the same user, or their own git commands fail on it.
	chownTree(filepath.Join(o.Dir, ".git"), o.User)
}

// appliedOwnershipPaths is every path an apply may have written as the server's
// user. That is more than the client's own edits: a forced sync also rewrites the
// remote's dirty paths back to the committed content, and read-tree does that as
// root — those paths are exactly what `discard` reports, and leaving them out of
// the chown set is how a mirrored checkout ends up with root-owned directories.
func appliedOwnershipPaths(changes []Change, discarded *Discarded) []Change {
	if discarded == nil || len(discarded.Paths) == 0 {
		return changes
	}
	seen := make(map[string]struct{}, len(changes))
	out := make([]Change, 0, len(changes)+len(discarded.Paths))
	for _, c := range changes {
		seen[c.Path] = struct{}{}
		out = append(out, c)
	}
	for _, p := range discarded.Paths {
		if _, ok := seen[p]; ok {
			continue
		}
		seen[p] = struct{}{}
		out = append(out, Change{Path: p})
	}
	return out
}

// chownPaths hands the files an apply wrote to the user, leaving the rest alone.
// The top-level entries of each path (its directory chain) are done as well so a
// newly created directory is writable by its owner.
func chownPaths(dir, user string, paths []Change) {
	u, err := userpkg.Lookup(user)
	if err != nil {
		return
	}
	uid, gid := parseID(u.Uid), parseID(u.Gid)
	if uid < 0 || gid < 0 {
		return
	}
	done := map[string]struct{}{}
	own := func(p string) {
		if _, ok := done[p]; ok {
			return
		}
		done[p] = struct{}{}
		_ = os.Lchown(p, uid, gid)
	}
	own(dir)
	for _, c := range paths {
		full := filepath.Join(dir, filepath.FromSlash(c.Path))
		own(full)
		for parent := filepath.Dir(full); strings.HasPrefix(parent, dir) && parent != dir; parent = filepath.Dir(parent) {
			own(parent)
		}
	}
}

// forceRemovals lists the untracked paths a forced sync must delete: everything
// the client's exclusion set does not cover. Ignored files are included, since
// under force the client's ignore rules replace this checkout's.
func forceRemovals(dir string, ignored []string) ([]string, error) {
	untracked, err := untrackedPaths(dir)
	if err != nil {
		return nil, err
	}
	// A nested checkout is another worktree, not a stray file: a forced sync must
	// not delete one (its directory is not empty either, but the point is that it
	// is not ours to remove).
	nested := nestedCheckouts(dir)
	var keep []string
	for _, p := range filterNotIn(untracked, normalizeExcludes(ignored)) {
		if inAnyDir(p, nested) {
			continue
		}
		// Executables never travel (see dropExecutables), so a binary this machine
		// does not have is not one the remote should lose.
		if isExecutable(dir, p) {
			continue
		}
		keep = append(keep, p)
	}
	return keep, nil
}

// inAnyDir reports whether path lies inside (or is) one of the directories.
func inAnyDir(path string, dirs []string) bool {
	for _, d := range dirs {
		d = strings.TrimSuffix(d, "/")
		if path == d || strings.HasPrefix(path, d+"/") {
			return true
		}
	}
	return false
}

// dropStaleSnapshotFiles removes paths that the previous sync created and the new
// snapshot does not have. Only files recorded in refs/gitp2p/last-sync are
// touched, so nothing the user put there is at risk.
func dropStaleSnapshotFiles(dir, snapshot string) error {
	out, err := gitOutput(dir, "rev-parse", "-q", "--verify", "refs/gitp2p/last-sync")
	if err != nil {
		return nil // nothing was applied here before
	}
	prev := strings.TrimSpace(out)
	if prev == "" || prev == snapshot {
		return nil
	}
	prevFiles, err := treeFiles(dir, prev)
	if err != nil {
		return err
	}
	nextFiles, err := treeFiles(dir, snapshot)
	if err != nil {
		return err
	}
	for path := range prevFiles {
		if _, keep := nextFiles[path]; keep {
			continue
		}
		full := filepath.Join(dir, filepath.FromSlash(path))
		if err := os.Remove(full); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("apply: remove stale %s: %w", path, err)
		}
	}
	return nil
}

// treeFiles lists the file paths of a commit-ish.
func treeFiles(dir, rev string) (map[string]struct{}, error) {
	out, err := gitOutput(dir, "ls-tree", "-r", "-z", "--name-only", rev)
	if err != nil {
		return nil, fmt.Errorf("apply: list %s: %w", rev, err)
	}
	files := make(map[string]struct{})
	for _, p := range strings.Split(out, "\x00") {
		if p != "" {
			files[p] = struct{}{}
		}
	}
	return files, nil
}

// gitIn runs one git command on the checkout with the request's timeout.
func gitIn(o ApplyOptions, args ...string) (string, error) {
	out, err := gitOutputTimeout(o.Dir, o.Timeout, args...)
	if err != nil {
		return "", fmt.Errorf("%s: %w", strings.Join(args, " "), err)
	}
	return out, nil
}

func isHexSHA(s string) bool {
	if len(s) != 40 && len(s) != 64 {
		return false
	}
	for _, r := range s {
		if !strings.ContainsRune("0123456789abcdef", r) {
			return false
		}
	}
	return true
}

func short(s string) string {
	if len(s) > 9 {
		return s[:9]
	}
	return s
}

func stringOr(s string, err error) string {
	if err != nil {
		return ""
	}
	return s
}

var _ = strconv.Itoa
