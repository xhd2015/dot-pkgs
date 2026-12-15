package gitp2p

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// SyncRequest is what the client asks the server to apply. It travels as the
// "meta" part of the multipart POST /api/gitp2p/{repo}/sync, next to the bundle.
type SyncRequest struct {
	Repo     string   `json:"repo"`
	Target   string   `json:"target"`   // local HEAD: where the remote pointer should end up
	Snapshot string   `json:"snapshot"` // snapshot commit: content the remote working tree gets
	Ignored  []string `json:"ignored"`  // effective exclusion set both sides used
	Paths    int      `json:"paths"`
	Bytes    int64    `json:"bytes"`
	Force    bool     `json:"force"`
	User     string   `json:"user,omitempty"` // expands a leading "~" in Repo
}

// SyncResponse is the server's report.
type SyncResponse struct {
	Action     string     `json:"action"` // "ff", "files", "ff+files" (prefixed with force+ when forced)
	HeadBefore string     `json:"head_before"`
	HeadAfter  string     `json:"head_after"`
	TreeAfter  string     `json:"tree_after"`
	Paths      int        `json:"paths"`
	Ms         int64      `json:"ms"`
	Forced     bool       `json:"forced,omitempty"`
	Backup     *Backup    `json:"backup,omitempty"`
	Discarded  *Discarded `json:"discarded,omitempty"`
}

// FactsProvider reports the remote checkout's state over the caller's transport
// (in practice the agent's /facts endpoint).
type FactsProvider interface {
	Facts(ctx context.Context, remotePath string, req FactsRequest) (Facts, error)
}

// Uploader ships a bundle to the remote and has it applied there.
type Uploader interface {
	UploadSync(ctx context.Context, req SyncRequest, bundle []byte) (SyncResponse, error)
}

// Conflict is one path where the two checkouts disagree and syncing would lose
// someone's work. Keeping the paths (not just a count) is what lets a user
// decide whether to force.
type Conflict struct {
	Path   string `json:"path"`
	Reason string `json:"reason"` // both-edited | remote-only-change
	Local  string `json:"local_blob,omitempty"`
	Remote string `json:"remote_blob,omitempty"`
}

// ConflictError means the sync refused to touch the remote because doing so
// would discard work that only exists there.
type ConflictError struct {
	Reason string
	Detail []string
}

func (e *ConflictError) Error() string {
	if len(e.Detail) == 0 {
		return e.Reason
	}
	return e.Reason + ": " + strings.Join(e.Detail, ", ")
}

// SyncOptions configures Sync.
//
// Force makes the remote match this machine even when that destroys work only
// the remote had; the server backs the remote up first.
type SyncOptions struct {
	Local  string
	Remote string
	User   string

	Excludes []string
	DryRun   bool
	Force    bool
	MaxBytes int64
	MaxPaths int
	TempDir  string
	Facts    FactsProvider
	Fetcher  Fetcher
	Uploader Uploader
}

// SyncResult describes what Sync did (or would do, in dry-run mode).
type SyncResult struct {
	Local  Snapshot
	Remote Facts
	// Mode is the ignore mode that applied ("union" or "local").
	Mode IgnoreMode
	// EffectiveIgnored is the exclusion set both sides used.
	EffectiveIgnored []string
	// LocalIgnored is this machine's own ignore set, for reporting.
	LocalIgnored []string
	// Conflicts lists the paths that block a sync, when there are any.
	Conflicts []Conflict
	// Discards is what a forced sync would drop (also filled for dry runs).
	Discards []Conflict
	State    State
	Ahead    int
	Behind   int
	Action   string // "noop", "ff", "files", "ff+files"
	Bytes    int64
	Paths    int
	Noop     bool
	Applied  *SyncResponse
}

// Sync makes the remote checkout match this machine's, transferring only what
// differs. Without a conflict it never discards remote work: the remote must
// either be unmodified relative to its own HEAD, or hold exactly the snapshot a
// previous Sync applied there (refs/gitp2p/last-sync).
func Sync(ctx context.Context, o SyncOptions) (SyncResult, error) {
	var res SyncResult
	if strings.TrimSpace(o.Local) == "" || strings.TrimSpace(o.Remote) == "" {
		return res, fmt.Errorf("gitp2p sync: Local and Remote are required")
	}
	if o.Facts == nil || o.Uploader == nil {
		return res, fmt.Errorf("gitp2p sync: Facts and Uploader are required")
	}
	explicit := normalizeExcludes(o.Excludes)
	if o.Excludes == nil {
		explicit = normalizeExcludes(DefaultExcludes())
	}

	// Which ignore rules apply: both sides' by default, only ours when forced.
	mode := IgnoreUnion
	if o.Force {
		mode = IgnoreLocal
	}
	localIgnored, err := Ignored(o.Local)
	if err != nil {
		return res, err
	}

	// The server merges its own ignore set with ours and answers the effective
	// set; both sides then take their snapshot with exactly that set, which is
	// what keeps the two trees comparable.
	remote, err := o.Facts.Facts(ctx, o.Remote, FactsRequest{
		Ignored:  localIgnored,
		Mode:     mode,
		Excludes: explicit,
		User:     o.User,
	})
	if err != nil {
		return res, err
	}
	res.Remote = remote
	res.Mode = mode

	// The server echoes the expanded, validated path. Everything that reaches the
	// git protocol endpoint must use it: that endpoint has no idea about "~".
	remotePath := o.Remote
	if strings.TrimSpace(remote.Path) != "" {
		remotePath = remote.Path
	}
	res.LocalIgnored = localIgnored
	res.EffectiveIgnored = remote.EffectiveIgnored

	local, err := TakeSnapshot(o.Local, SnapshotOptions{
		Excludes:       remote.EffectiveIgnored,
		IncludeIgnored: o.Force,
		MaxPaths:       o.MaxPaths,
	})
	if err != nil {
		return res, err
	}
	res.Local = local

	// ---- layer 1: history -------------------------------------------------
	scratch, cleanup, err := scratchRepo(o.TempDir)
	if err != nil {
		return res, err
	}
	defer cleanup()

	if local.Head == remote.Head {
		res.State = StateIdentical
	} else {
		if o.Fetcher == nil {
			return res, fmt.Errorf("gitp2p sync: Fetcher is required when the two HEADs differ")
		}
		if err := o.Fetcher.Fetch(ctx, remotePath, remote.Head, scratch); err != nil {
			return res, fmt.Errorf("fetch %s from %s: %w", remote.Head, o.Remote, err)
		}
		if _, err := gitOutput(scratch, "fetch", "--quiet", o.Local, local.Head); err != nil {
			return res, fmt.Errorf("seed local commit %s: %w", local.Head, err)
		}
		res.State, res.Ahead, res.Behind, err = Classify(scratch, local.Head, remote.Head)
		if err != nil {
			return res, err
		}
	}

	switch res.State {
	case StateIdentical, StateAhead:
		// A fast-forward is safe: the remote has nothing we lack.
	case StateBehind:
		if o.Force {
			break
		}
		return res, &ConflictError{
			Reason: fmt.Sprintf("remote has %d commit(s) this machine does not have", res.Behind),
			Detail: []string{"run `gitp2p status` to inspect, or fetch them first"},
		}
	case StateDiverged:
		if o.Force {
			break
		}
		return res, &ConflictError{
			Reason: fmt.Sprintf("histories diverged (local ahead %d, remote ahead %d)", res.Ahead, res.Behind),
		}
	default:
		return res, fmt.Errorf("gitp2p sync: cannot relate %s to %s (no common history)", local.Head, remote.Head)
	}

	// ---- layer 2: files ---------------------------------------------------
	conflicts := classifyPaths(local, remote)
	res.Conflicts = conflicts
	if o.Force {
		res.Discards = conflicts
	}
	filesDiffer := local.Tree != remote.Tree
	if filesDiffer {
		// Overwriting is only safe when the remote's working tree is either
		// untouched (equal to its own HEAD) or exactly what a previous sync put
		// there.
		remoteUntouched := remote.HeadTree != "" && remote.Tree == remote.HeadTree
		remoteIsOurs := remote.LastSyncTree != "" && remote.Tree == remote.LastSyncTree
		if !remoteUntouched && !remoteIsOurs && !o.Force {
			return res, &ConflictError{
				Reason: fmt.Sprintf("remote has %d uncommitted path(s) this machine never pushed", remote.Dirty),
				Detail: conflictDetail(conflicts),
			}
		}
	}

	switch {
	case (res.State == StateAhead || res.State == StateBehind || res.State == StateDiverged) && filesDiffer:
		res.Action = "ff+files"
	case res.State == StateAhead || res.State == StateBehind || res.State == StateDiverged:
		res.Action = "ff"
	case filesDiffer:
		res.Action = "files"
	default:
		res.Action = "noop"
		res.Noop = true
		return res, nil
	}
	if o.Force {
		res.Action = "force+" + res.Action
	}

	// ---- build the payload ------------------------------------------------
	snapCommit, err := snapshotCommit(o.Local, local)
	if err != nil {
		return res, err
	}
	// The snapshot commit is dangling by design, so a plain "fetch <path> <sha>"
	// would be refused (unadvertised object). Publishing it under a transient ref
	// for the duration of the fetch keeps both properties: no lasting local
	// change, and a normal advertised fetch.
	if _, err := gitOutput(o.Local, "update-ref", "refs/gitp2p/snap", snapCommit); err != nil {
		return res, fmt.Errorf("gitp2p sync: publish snapshot ref: %w", err)
	}
	defer func() {
		_, _ = gitOutput(o.Local, "update-ref", "-d", "refs/gitp2p/snap")
	}()
	if _, err := gitOutput(scratch, "fetch", "--quiet", o.Local, "refs/gitp2p/snap:refs/gitp2p/snap"); err != nil {
		return res, fmt.Errorf("seed snapshot commit: %w", err)
	}
	bundlePath := filepath.Join(scratch, "sync.bundle")
	bundleArgs := []string{"bundle", "create", bundlePath, "refs/gitp2p/snap", "--not", remote.Head}
	if _, err := gitOutput(scratch, bundleArgs...); err != nil {
		return res, fmt.Errorf("create bundle: %w", err)
	}
	defer os.Remove(bundlePath)

	info, err := os.Stat(bundlePath)
	if err != nil {
		return res, err
	}
	res.Bytes = info.Size()
	res.Paths = local.Dirty

	maxBytes := o.MaxBytes
	if maxBytes == 0 {
		maxBytes = 64 << 20
	}
	if res.Bytes > maxBytes {
		return res, fmt.Errorf("gitp2p sync: payload is %d bytes, over the %d byte limit (narrow --exclude)", res.Bytes, maxBytes)
	}
	if o.DryRun {
		return res, nil
	}

	bundle, err := os.ReadFile(bundlePath)
	if err != nil {
		return res, err
	}
	applied, err := o.Uploader.UploadSync(ctx, SyncRequest{
		Repo:     remotePath,
		Target:   local.Head,
		Snapshot: snapCommit,
		Ignored:  res.EffectiveIgnored,
		Paths:    local.Dirty,
		Bytes:    res.Bytes,
		Force:    o.Force,
		User:     o.User,
	}, bundle)
	if err != nil {
		return res, err
	}
	res.Applied = &applied
	return res, nil
}

// classifyPaths compares the two snapshots path by path and returns the ones a
// sync would resolve by discarding this machine's or the server's version.
func classifyPaths(local Snapshot, remote Facts) []Conflict {
	localByPath := make(map[string]Change, len(local.Paths))
	for _, c := range local.Paths {
		localByPath[c.Path] = c
	}
	var conflicts []Conflict
	for _, rc := range remote.Changes {
		lc, localChanged := localByPath[rc.Path]
		if localChanged && lc.Blob == rc.Blob {
			continue // both sides converge on the same content
		}
		if localChanged {
			conflicts = append(conflicts, Conflict{
				Path: rc.Path, Reason: "both-edited", Local: lc.Blob, Remote: rc.Blob,
			})
			continue
		}
		conflicts = append(conflicts, Conflict{
			Path: rc.Path, Reason: "remote-only-change", Remote: rc.Blob,
		})
	}
	sort.Slice(conflicts, func(i, j int) bool { return conflicts[i].Path < conflicts[j].Path })
	return conflicts
}

// conflictDetail renders up to 10 conflicting paths for an error message.
func conflictDetail(conflicts []Conflict) []string {
	if len(conflicts) == 0 {
		return []string{"these edits exist only on the remote; sync will not overwrite them"}
	}
	var paths []string
	for i, c := range conflicts {
		if i == 10 {
			paths = append(paths, fmt.Sprintf("+%d more", len(conflicts)-10))
			break
		}
		paths = append(paths, fmt.Sprintf("%s (%s)", c.Path, c.Reason))
	}
	return []string{
		"paths: " + strings.Join(paths, ", "),
		"run with --force-match-local to replace them (the server keeps a backup)",
	}
}

// snapshotCommit writes the local working tree as a commit parented on HEAD, so
// the remote can materialise it with a single read-tree. The object is dangling
// on purpose: no ref, no index and no working-tree change on this machine.
func snapshotCommit(localDir string, s Snapshot) (string, error) {
	out, err := gitOutput(localDir, "commit-tree", s.Tree, "-p", s.Head, "-m", "gitp2p snapshot")
	if err != nil {
		return "", fmt.Errorf("gitp2p sync: snapshot commit: %w", err)
	}
	return strings.TrimSpace(out), nil
}
