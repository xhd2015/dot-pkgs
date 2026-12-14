package gitp2p

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// SyncRequest is what the client asks the server to apply. It travels in the
// query string of POST /api/gitp2p/{repo}/sync while the bundle is the body.
type SyncRequest struct {
	Repo     string
	Target   string // local HEAD: where the remote pointer should end up
	Snapshot string // snapshot commit: the content the remote working tree gets
	Excludes []string
	Paths    int
	Bytes    int64
	Force    bool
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

// RemoteProber reports the remote checkout's state over the caller's transport
// (in practice one exec call on the remote host).
type RemoteProber interface {
	Probe(ctx context.Context, remotePath string, excludes []string) (Facts, error)
}

// Uploader ships a bundle to the remote and has it applied there.
type Uploader interface {
	UploadSync(ctx context.Context, req SyncRequest, bundle []byte) (SyncResponse, error)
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

	Excludes []string
	DryRun   bool
	Force    bool
	MaxBytes int64
	MaxPaths int
	TempDir  string
	Prober   RemoteProber
	Fetcher  Fetcher
	Uploader Uploader
}

// SyncResult describes what Sync did (or would do, in dry-run mode).
type SyncResult struct {
	Local   Snapshot
	Remote  Facts
	State   State
	Ahead   int
	Behind  int
	Action  string // "noop", "ff", "files", "ff+files"
	Bytes   int64
	Paths   int
	Noop    bool
	Applied *SyncResponse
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
	if o.Prober == nil || o.Uploader == nil {
		return res, fmt.Errorf("gitp2p sync: Prober and Uploader are required")
	}
	excludes := normalizeExcludes(o.Excludes)
	if o.Excludes == nil {
		excludes = normalizeExcludes(DefaultExcludes())
	}

	local, err := TakeSnapshot(o.Local, SnapshotOptions{Excludes: excludesOrDefault(o.Excludes), MaxPaths: o.MaxPaths})
	if err != nil {
		return res, err
	}
	res.Local = local

	remote, err := o.Prober.Probe(ctx, o.Remote, excludes)
	if err != nil {
		return res, err
	}
	res.Remote = remote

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
		if err := o.Fetcher.Fetch(ctx, o.Remote, remote.Head, scratch); err != nil {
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
				Detail: []string{"these edits exist only on the remote; sync will not overwrite them"},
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
		Repo:     o.Remote,
		Target:   local.Head,
		Snapshot: snapCommit,
		Excludes: excludes,
		Paths:    local.Dirty,
		Bytes:    res.Bytes,
		Force:    o.Force,
	}, bundle)
	if err != nil {
		return res, err
	}
	res.Applied = &applied
	return res, nil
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

func excludesOrDefault(excludes []string) []string {
	if excludes == nil {
		return DefaultExcludes()
	}
	return excludes
}
