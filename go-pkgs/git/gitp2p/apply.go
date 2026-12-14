package gitp2p

import (
	"fmt"
	"os"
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
	// Excludes must match the client's, so both sides compute the same
	// snapshot tree.
	Excludes []string
	// MaxBundleBytes caps the payload (0 means no limit; the handler enforces
	// its own limit while reading the body).
	MaxBundleBytes int64
}

// ApplyResult reports what changed.
type ApplyResult struct {
	Action     string `json:"action"`
	HeadBefore string `json:"head_before"`
	HeadAfter  string `json:"head_after"`
	TreeAfter  string `json:"tree_after"`
	Paths      int    `json:"paths"`
	Ms         int64  `json:"ms"`
}

// ApplyBundle brings the checkout to the state described by target + snapshot.
//
// It refuses to touch anything unless the checkout's working tree is either
// unmodified relative to its own HEAD or identical to the snapshot recorded by
// the previous apply (refs/gitp2p/last-sync). That is what makes a repeated
// sync safe: the "dirt" left behind by the previous sync is recognised as ours.
func ApplyBundle(o ApplyOptions) (ApplyResult, error) {
	start := time.Now()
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

	headBefore, err := gitOutput(o.Dir, "rev-parse", "HEAD")
	if err != nil {
		return res, fmt.Errorf("apply: %s is not a git worktree: %w", o.Dir, err)
	}
	res.HeadBefore = strings.TrimSpace(headBefore)

	// --- safety gate: only overwrite what we are allowed to overwrite -------
	// HEAD with the same excludes applied: comparing an unfiltered HEAD tree
	// with a filtered snapshot would call every checkout "modified".
	headTreeVal, err := SnapshotTree(o.Dir, "HEAD", excludesOrDefault(o.Excludes))
	if err != nil {
		return res, fmt.Errorf("apply: read HEAD tree: %w", err)
	}
	current, err := TakeSnapshot(o.Dir, SnapshotOptions{Excludes: excludesOrDefault(o.Excludes)})
	if err != nil {
		return res, err
	}
	lastSyncTree, _ := gitOutput(o.Dir, "rev-parse", "-q", "--verify", "refs/gitp2p/last-sync^{tree}")
	lastSyncTree = strings.TrimSpace(lastSyncTree)
	if current.Tree != headTreeVal && (lastSyncTree == "" || current.Tree != lastSyncTree) {
		return res, &ConflictError{
			Reason: fmt.Sprintf("remote has %d uncommitted path(s) this machine never pushed", current.Dirty),
			Detail: []string{"refusing to overwrite them"},
		}
	}

	// --- bring the objects in ---------------------------------------------
	if _, err := gitOutput(o.Dir, "bundle", "verify", o.BundlePath); err != nil {
		return res, fmt.Errorf("apply: verify bundle: %w", err)
	}
	if _, err := gitOutput(o.Dir, "fetch", "--quiet", "--no-tags", o.BundlePath, "refs/gitp2p/snap"); err != nil {
		return res, fmt.Errorf("apply: fetch bundle: %w", err)
	}
	if _, err := gitOutput(o.Dir, "cat-file", "-e", o.Snapshot+"^{commit}"); err != nil {
		return res, fmt.Errorf("apply: snapshot %s is not in the bundle", o.Snapshot)
	}
	if _, err := gitOutput(o.Dir, "cat-file", "-e", o.Target+"^{commit}"); err != nil {
		return res, fmt.Errorf("apply: target %s is not in the bundle", o.Target)
	}

	// --- move the pointer (fast-forward only) ------------------------------
	action := "files"
	if res.HeadBefore != o.Target {
		if _, err := gitOutput(o.Dir, "merge-base", "--is-ancestor", res.HeadBefore, o.Target); err != nil {
			return res, &ConflictError{
				Reason: fmt.Sprintf("remote HEAD %s is not an ancestor of %s", short(res.HeadBefore), short(o.Target)),
			}
		}
		if _, err := gitOutput(o.Dir, "reset", "--hard", o.Target); err != nil {
			return res, fmt.Errorf("apply: reset: %w", err)
		}
		action = "ff"
	}

	// --- put the client's working tree in place ---------------------------
	// read-tree moves index + working tree to the snapshot without moving HEAD,
	// so `git status` afterwards reports exactly the client's uncommitted state.
	if _, err := gitOutput(o.Dir, "read-tree", "-u", "--reset", o.Snapshot); err != nil {
		return res, fmt.Errorf("apply: read-tree snapshot: %w", err)
	}
	if _, err := gitOutput(o.Dir, "reset", "-q"); err != nil {
		return res, fmt.Errorf("apply: unstage: %w", err)
	}
	if action == "ff" {
		action = "ff+files"
	}

	after, err := TakeSnapshot(o.Dir, SnapshotOptions{Excludes: excludesOrDefault(o.Excludes)})
	if err != nil {
		return res, err
	}
	wantTree, err := headTree(o.Dir, o.Snapshot)
	if err != nil {
		return res, fmt.Errorf("apply: read snapshot tree: %w", err)
	}
	if after.Tree != wantTree {
		return res, fmt.Errorf("apply: result tree %s does not match the requested snapshot %s", after.Tree, wantTree)
	}
	res.HeadAfter = strings.TrimSpace(stringOr(gitOutput(o.Dir, "rev-parse", "HEAD")))
	res.TreeAfter = after.Tree
	res.Paths = len(after.Paths)
	res.Action = action

	// Remember what we applied, so the next sync recognises it as its own work
	// instead of refusing to overwrite "remote edits".
	if _, err := gitOutput(o.Dir, "update-ref", "refs/gitp2p/last-sync", o.Snapshot); err != nil {
		return res, fmt.Errorf("apply: record last sync: %w", err)
	}
	res.Ms = time.Since(start).Milliseconds()
	return res, nil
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
