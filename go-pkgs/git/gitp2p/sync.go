package gitp2p

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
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
	User     string   `json:"user,omitempty"`   // expands a leading "~" in Repo
	Source   string   `json:"source,omitempty"` // this checkout's path, recorded on the remote
	OwnerID  string   `json:"owner_id,omitempty"`
	Host     string   `json:"host,omitempty"` // and the machine it runs on

	// RemoteTree is what this machine's facts call reported for the remote
	// checkout, plus the paths it found changed. The server uses them for its
	// safety gate when a stat-level check confirms nothing moved since; when it
	// cannot confirm, it takes a full snapshot as before.
	RemoteTree        string   `json:"remote_tree,omitempty"`
	RemoteDirty       int      `json:"remote_dirty,omitempty"`
	RemoteChangedPath []string `json:"remote_changed_paths,omitempty"`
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

// Initializer finds or creates the cache repository and turns a missing remote
// path into a worktree of it. It is only used when a forced sync targets a path
// that does not exist yet (or is empty).
type Initializer interface {
	LookupCache(ctx context.Context, req CacheRequest) (CacheInfo, error)
	PushCache(ctx context.Context, cache string, bundle []byte, shallow []string) error
	InitWorktree(ctx context.Context, req InitRequest) (InitResult, error)
}

// Claimer records which checkout a remote worktree belongs to. A sync that
// changes nothing still has to claim the worktree, otherwise the next agent to
// arrive would consider it free.
type Claimer interface {
	Claim(ctx context.Context, repo string, owner Owner) error
}

// Uploader ships a bundle to the remote and has it applied there.
type Uploader interface {
	UploadSync(ctx context.Context, req SyncRequest, bundle []byte) (SyncResponse, error)
}

// InitReport records what a first sync had to set up.
type InitReport struct {
	RemoteState string     `json:"remote_state"` // missing | empty
	Cache       CacheInfo  `json:"cache"`
	CloneBytes  int64      `json:"clone_bytes"`
	Worktree    InitResult `json:"worktree"`
}

// Conflict is one path where the two checkouts disagree and syncing would lose
// someone's work. Keeping the paths (not just a count) is what lets a user
// decide whether to force.
type Conflict struct {
	Path   string `json:"path"`
	Reason string `json:"reason"` // both-edited | remote-only-change
	// Kind says what the remote path is, which is what decides how to resolve it:
	// an untracked file on the remote can simply be deleted, a modified tracked
	// file is someone's edit, and a both-edited path needs a decision either way.
	Kind   string `json:"kind,omitempty"` // untracked | modified | deleted | both-edited
	Local  string `json:"local_blob,omitempty"`
	Remote string `json:"remote_blob,omitempty"`
}

// ConflictError means the sync refused to touch the remote because doing so
// would discard work that only exists there.
type ConflictError struct {
	Reason string
	Detail []string
	// Kind names the state that blocked the sync, so a caller can say what the
	// way forward is: a missing path wants creating, remote edits want replacing.
	Kind string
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
	// ScratchDir, when set, keeps the fetch target between runs, so a repeated
	// sync only transfers what is new. Empty: a fresh one per run.
	ScratchDir  string
	Facts       FactsProvider
	Fetcher     Fetcher
	Uploader    Uploader
	Claimer     Claimer
	Initializer Initializer
	// Source is this checkout's absolute path, and OwnerID and Host identify the
	// checkout that claims the remote worktree. OwnerID, when set, is the
	// identity used for the claim; Host remains the machine it runs on.
	Source  string
	OwnerID string
	Host    string
	// OnStage, when set, is called as Sync reaches each milestone, with the
	// result filled in as far as it goes. Stage is one of "init", "local",
	// "classified" or "sending". A CLI uses it to print progress while the work
	// is still going instead of after everything finished.
	OnStage func(stage string, res SyncResult)
	// Origin overrides the local remote.origin.url (defaults to reading it).
	Origin string
	// Branch overrides the local branch name (defaults to reading it).
	Branch string
}

func (o SyncOptions) stage(name string, res SyncResult) {
	if o.OnStage != nil {
		o.OnStage(name, res)
	}
}

// Timing is how long one stage of a sync took, as a caller can show it.
type Timing struct {
	Stage string `json:"stage"`
	Ms    int64  `json:"ms"`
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
	// Init describes the initialisation of a missing/empty remote path.
	Init *InitReport
	// Owner is this checkout's identity, as recorded on the remote worktree.
	Owner   Owner
	State   State
	Ahead   int
	Behind  int
	Action  string // "noop", "ff", "files", "ff+files"
	Bytes   int64
	Paths   int
	Noop    bool
	Applied *SyncResponse
	// Timings breaks the run down by stage (remote-facts, local-facts, fetch,
	// snapshot, bundle, apply, claim), so a slow sync can be read instead of
	// guessed at. The server's own apply reports its steps (backup-branch,
	// backup, applied) with their own ms.
	Timings []Timing
}

// Sync makes the remote checkout match this machine's, transferring only what
// differs. Without a conflict it never discards remote work: the remote must
// either be unmodified relative to its own HEAD, or hold exactly the snapshot a
// previous Sync applied there (refs/gitp2p/last-sync).
func Sync(ctx context.Context, o SyncOptions) (SyncResult, error) {
	var res SyncResult
	started := time.Now()
	last := started
	mark := func(stage string) {
		now := time.Now()
		res.Timings = append(res.Timings, Timing{Stage: stage, Ms: now.Sub(last).Milliseconds()})
		last = now
	}
	total := func() {
		res.Timings = append(res.Timings, Timing{Stage: "total", Ms: time.Since(started).Milliseconds()})
	}
	if strings.TrimSpace(o.Local) == "" || strings.TrimSpace(o.Remote) == "" {
		return res, fmt.Errorf("gitp2p sync: Local and Remote are required")
	}
	if o.Facts == nil || o.Uploader == nil {
		return res, fmt.Errorf("gitp2p sync: Facts and Uploader are required")
	}
	// Every command below runs either in the local checkout or in a scratch
	// repository that receives the local path as an argument, where "." would
	// resolve against the scratch directory instead of the checkout.
	localDir, err := filepath.Abs(o.Local)
	if err != nil {
		return res, fmt.Errorf("gitp2p sync: resolve --local: %w", err)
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
	mark("remote-facts")

	// Who owns this worktree? Checked before anything travels: two agents on one
	// machine (or two machines) must not write into the same checkout, and force
	// does not override a claim that belongs to someone else.
	this := Owner{Source: o.Source, OwnerID: o.OwnerID, Host: o.Host, User: o.User}
	res.Owner = this
	if remote.State == StatePathRepo && remote.Mapping != nil && !remote.Mapping.Matches(this.Source, this.OwnerID, this.Host) {
		// The record arrived with the facts: it lives on the server's disk, so the
		// comparison has to use what /facts reported rather than re-reading a path
		// that does not exist here.
		return res, &MappingError{
			Remote: remotePathOf(remote, o.Remote),
			Owner:  remote.Mapping,
			This:   this,
			GitDir: remote.GitDir,
		}
	}

	// The server echoes the expanded, validated path. Everything that reaches the
	// git protocol endpoint must use it: that endpoint has no idea about "~".
	remotePath := o.Remote
	if strings.TrimSpace(remote.Path) != "" {
		remotePath = remote.Path
	}
	res.LocalIgnored = localIgnored
	res.EffectiveIgnored = remote.EffectiveIgnored

	// A path that is not a checkout yet: only a forced sync creates it, as a
	// worktree of the cached repository for this origin.
	if state := remote.State; state != "" && state != StatePathRepo {
		if state == StatePathNotEmpty {
			// A directory holding nothing but nested checkouts is a parent
			// worktree about to be created over them; the server decides, so a
			// forced sync asks it. Anything else stays a refusal.
			if !o.Force {
				return res, &ConflictError{
					Reason: fmt.Sprintf("remote path is not a git checkout: %s", remote.Path),
					Detail: []string{
						"something else already lives there (a parent directory of another worktree, for instance)",
						"pick another target with --remote <path>",
					},
					Kind: "remote-not-checkout",
				}
			}
		}
		if !o.Force {
			// A missing path is the first sync, not a conflict: the caller words
			// this differently from a path that already holds someone's edits.
			return res, &ConflictError{
				Reason: fmt.Sprintf("remote path is %s: %s", state, remote.Path),
				Detail: []string{"the first sync creates it as a worktree of the cached repository"},
				Kind:   "remote-missing",
			}
		}
		if o.DryRun {
			// A dry run must not create anything. Creating the checkout just to compare
			// against it would make the preview the first sync: describe the plan from
			// the local side instead and stop before any remote comparison, which has
			// nothing to compare against yet.
			local, snapErr := TakeSnapshot(localDir, SnapshotOptions{
				Excludes:       remote.EffectiveIgnored,
				IncludeIgnored: o.Force,
				MaxPaths:       o.MaxPaths,
			})
			if snapErr != nil {
				return res, snapErr
			}
			res.Local = local
			res.Remote = remote
			res.LocalIgnored = localIgnored
			res.Mode = mode
			res.EffectiveIgnored = remote.EffectiveIgnored
			res.Paths = local.Dirty
			res.Bytes = local.Bytes
			res.Action = "init"
			res.Init = &InitReport{RemoteState: state}
			o.stage("init-plan", res)
			mark("init-plan")
			total()
			return res, nil
		}
		if o.Initializer == nil {
			return res, fmt.Errorf("gitp2p sync: remote path is %s and no initializer is available", state)
		}
		report, initErr := initialise(ctx, o, remotePath, state)
		if initErr != nil {
			return res, initErr
		}
		res.Init = &report

		// The path is a checkout now: read its state again so the rest of the
		// sync runs against the real thing.
		remote, err = o.Facts.Facts(ctx, o.Remote, FactsRequest{
			Ignored:  localIgnored,
			Mode:     mode,
			Excludes: explicit,
			User:     o.User,
		})
		if err != nil {
			return res, err
		}
		res.Remote = remote
		res.EffectiveIgnored = remote.EffectiveIgnored
		if strings.TrimSpace(remote.Path) != "" {
			remotePath = remote.Path
		}
		o.stage("init", res)
		mark("init")
	}

	local, err := TakeSnapshot(localDir, SnapshotOptions{
		Excludes:       remote.EffectiveIgnored,
		IncludeIgnored: o.Force,
		MaxPaths:       o.MaxPaths,
	})
	if err != nil {
		return res, err
	}
	res.Local = local
	mark("local-facts")
	o.stage("local", res)

	// ---- layer 1: history -------------------------------------------------
	scratch, cleanup, err := scratchRepo(o.TempDir, o.ScratchDir)
	if err != nil {
		return res, err
	}
	defer cleanup()

	switch {
	case local.Head == remote.Head:
		res.State = StateIdentical
	case hasCommit(localDir, remote.Head):
		// This machine already holds the remote head (it was synced from here, or
		// the branch moved aside): the ancestry question is answered locally. A
		// fetch would download a large repository's whole history to re-learn what
		// the local repository already holds.
		res.State, res.Ahead, res.Behind, err = Classify(localDir, local.Head, remote.Head)
		if err != nil {
			return res, err
		}
	default:
		// The remote has commits this machine lacks: they have to travel.
		// Seed the scratch repository from the local side first: that is a local
		// read, while fetching the same commits back over the wire would download
		// them twice. A shallow local checkout only knows its own window
		// of history; without --update-shallow the fetch reports "shallow roots
		// are not allowed to be updated" and silently lands no ref at all.
		if _, err := gitOutput(scratch, "fetch", "--quiet", "--update-shallow", localDir, local.Head); err != nil {
			return res, fmt.Errorf("seed local commit %s: %w", local.Head, err)
		}
		if o.Fetcher == nil {
			return res, fmt.Errorf("gitp2p sync: Fetcher is required when the two HEADs differ")
		}
		// Tell the caller the history is about to travel: a big repository takes
		// minutes over the wire, and silence reads as a hang.
		o.stage("fetching", res)
		if err := o.Fetcher.Fetch(ctx, remotePath, remote.Head, scratch); err != nil {
			return res, fmt.Errorf("fetch %s from %s: %w", remote.Head, o.Remote, err)
		}
		mark("fetch")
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
		remoteIsOurs := remote.LastAppliedTree != "" && remote.Tree == remote.LastAppliedTree
		if !remoteUntouched && !remoteIsOurs && !o.Force {
			return res, &ConflictError{
				Reason: fmt.Sprintf("remote has %d uncommitted path(s) this machine never pushed", remote.Dirty),
				Detail: conflictDetail(conflicts),
				Kind:   "remote-edits",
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
		if err := o.claim(ctx, remotePath, this, res); err != nil {
			return res, err
		}
		mark("claim")
		total()
		return res, nil
	}
	if o.Force {
		res.Action = "force+" + res.Action
	}
	o.stage("classified", res)

	// ---- build the payload ------------------------------------------------
	snapCommit, err := snapshotCommit(localDir, local)
	if err != nil {
		return res, err
	}
	mark("snapshot")
	// The snapshot commit is dangling by design, so a plain "fetch <path> <sha>"
	// would be refused (unadvertised object). Publishing it under a transient ref
	// for the duration of the fetch keeps both properties: no lasting local
	// change, and a normal advertised fetch.
	if _, err := gitOutput(localDir, "update-ref", "refs/gitp2p/snap", snapCommit); err != nil {
		return res, fmt.Errorf("gitp2p sync: publish snapshot ref: %w", err)
	}
	defer func() {
		_, _ = gitOutput(localDir, "update-ref", "-d", "refs/gitp2p/snap")
	}()

	// The bundle is cut where both ends of the comparison already are. When this
	// checkout holds the remote head — the ordinary case — that is the checkout
	// itself: one `bundle create` and nothing else. Seeding a scratch repository
	// instead would carry the whole history of a large repository across for a
	// handful of changed files.
	builder := localDir
	if !hasCommit(localDir, remote.Head) {
		// The remote is ahead or diverged: its commits came over the wire into the
		// scratch repository, and the bundle is cut there, next to them.
		if _, err := gitOutput(scratch, "fetch", "--quiet", "--update-shallow", localDir, "+refs/gitp2p/snap:refs/gitp2p/snap"); err != nil {
			return res, fmt.Errorf("seed snapshot commit: %w", err)
		}
		if !hasCommit(scratch, remote.Head) && o.Fetcher != nil {
			o.stage("fetching", res)
			if err := o.Fetcher.Fetch(ctx, remotePath, remote.Head, scratch); err != nil {
				return res, fmt.Errorf("fetch %s from %s: %w", remote.Head, o.Remote, err)
			}
			mark("fetch")
		}
		builder = scratch
	}

	bundlePath := filepath.Join(scratch, "sync.bundle")
	bundleArgs := []string{"bundle", "create", bundlePath, "refs/gitp2p/snap", "--not", remote.Head}
	if _, err := gitOutput(builder, bundleArgs...); err != nil {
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
	mark("bundle")
	if o.DryRun {
		total()
		return res, nil
	}
	o.stage("sending", res)

	bundle, err := os.ReadFile(bundlePath)
	if err != nil {
		return res, err
	}
	// The remote's snapshot tree travels with the request so the apply can take
	// its safety gate from it instead of snapshotting the checkout again. The
	// paths come along for the discard report; a truncated list (MaxPaths) is
	// sent as nothing, and the server then snapshots as before.
	var remotePaths []string
	if len(remote.Changes) == remote.Dirty {
		for _, c := range remote.Changes {
			remotePaths = append(remotePaths, c.Path)
		}
	}
	applied, err := o.Uploader.UploadSync(ctx, SyncRequest{
		Repo:              remotePath,
		Target:            local.Head,
		Snapshot:          snapCommit,
		Ignored:           res.EffectiveIgnored,
		Paths:             local.Dirty,
		Bytes:             res.Bytes,
		Force:             o.Force,
		User:              o.User,
		Source:            o.Source,
		OwnerID:           o.OwnerID,
		Host:              o.Host,
		RemoteTree:        remote.Tree,
		RemoteDirty:       remote.Dirty,
		RemoteChangedPath: remotePaths,
	}, bundle)
	if err != nil {
		return res, err
	}
	res.Applied = &applied
	mark("apply")
	// The worktree is ours now; an applied sync already stamped it, but a claim
	// here keeps the noop path and the applied path identical from the outside.
	if err := o.claim(ctx, remotePath, this, res); err != nil {
		return res, err
	}
	mark("claim")
	total()
	return res, nil
}

// claim records this checkout as the owner of the remote worktree. Nothing is
// claimed for a dry run, and a caller that supplies no Claimer (an older client,
// or a test that does not care) is simply skipped.
func (o SyncOptions) claim(ctx context.Context, remotePath string, this Owner, res SyncResult) error {
	if o.Claimer == nil || o.Source == "" || o.DryRun {
		return nil
	}
	if err := o.Claimer.Claim(ctx, remotePath, this); err != nil {
		return err
	}
	res.Owner = this
	return nil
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
				Path: rc.Path, Reason: "both-edited", Kind: "both-edited",
				Local: lc.Blob, Remote: rc.Blob,
			})
			continue
		}
		conflicts = append(conflicts, Conflict{
			Path: rc.Path, Reason: "remote-only-change", Kind: changeKind(rc.Status), Remote: rc.Blob,
		})
	}
	sort.Slice(conflicts, func(i, j int) bool { return conflicts[i].Path < conflicts[j].Path })
	return conflicts
}

// changeKind names a remote change the way a reader can act on: an added path is
// an untracked file nobody committed, a modified one is somebody's edit.
func changeKind(status string) string {
	switch status {
	case "A":
		return "untracked"
	case "M":
		return "modified"
	case "D":
		return "deleted"
	case "T":
		return "type-changed"
	}
	return ""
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
		kind := c.Kind
		if kind == "" {
			kind = c.Reason
		}
		paths = append(paths, fmt.Sprintf("%s (%s)", c.Path, kind))
	}
	return []string{
		"paths: " + strings.Join(paths, ", "),
		"run with --force-match-local to replace them (the server keeps a backup)",
	}
}

// initialise turns a missing or empty remote path into a worktree of the cached
// repository for this origin, importing whatever commits the cache lacks.
func initialise(ctx context.Context, o SyncOptions, remotePath, state string) (InitReport, error) {
	report := InitReport{RemoteState: state}

	// Same reason as in Sync: paths handed to git commands that run elsewhere
	// (here: the bundle that travels to the cache) must be absolute.
	localDir, err := filepath.Abs(o.Local)
	if err != nil {
		return report, fmt.Errorf("gitp2p sync: resolve --local: %w", err)
	}
	head, branch, origin, err := localIdentity(localDir)
	if err != nil {
		return report, err
	}
	if o.Branch != "" {
		branch = o.Branch
	}
	if o.Origin != "" {
		origin = o.Origin
	}

	cache, err := o.Initializer.LookupCache(ctx, CacheRequest{
		Origin:   origin,
		Basename: filepath.Base(filepath.Clean(localDir)),
		Commit:   head,
		User:     o.User,
	})
	if err != nil {
		return report, err
	}
	report.Cache = cache

	// Only the commits the cache lacks travel; a cache that already holds this
	// commit costs nothing (the "commit has" case).
	if !cache.HasCommit {
		bundle, size, bundleErr := cacheBundle(localDir, head, cache.Tips, o.TempDir)
		if bundleErr != nil {
			return report, bundleErr
		}
		// An empty bundle means the cache already holds everything the commit
		// needs (its tips cover the history): nothing to send.
		if size > 0 {
			defer os.Remove(bundle)
			if err := o.Initializer.PushCache(ctx, cache.Cache, mustReadFile(bundle), ShallowBoundaries(localDir)); err != nil {
				return report, err
			}
			report.CloneBytes = size
		}
	}

	worktree, err := o.Initializer.InitWorktree(ctx, InitRequest{
		Cache:  cache.Cache,
		Commit: head,
		Branch: branch,
		User:   o.User,
		Target: remotePath,
	})
	if err != nil {
		return report, err
	}
	report.Worktree = worktree
	return report, nil
}

// cacheBundle writes a bundle of the local branch history that the cache does
// not have yet (tips are its existing refs, which become bundle prerequisites).
func cacheBundle(localDir, head string, tips []string, tempDir string) (path string, size int64, err error) {
	dir, err := os.MkdirTemp(tempDir, "gitp2p-cache-")
	if err != nil {
		return "", 0, err
	}
	path = filepath.Join(dir, "cache.bundle")
	defer func() {
		if err != nil {
			_ = os.RemoveAll(dir)
		}
	}()

	// A raw commit cannot be bundled; publish it under a transient ref.
	const ref = "refs/gitp2p/cache"
	if _, err = gitOutput(localDir, "update-ref", ref, head); err != nil {
		return "", 0, err
	}
	defer func() { _, _ = gitOutput(localDir, "update-ref", "-d", ref) }()

	// The cache's refs are only useful as prerequisites when this checkout also
	// has them: bundling `--not <unknown>` fails with "bad object", and a ref the
	// cache holds from some other history says nothing about what is missing here.
	known := make([]string, 0, len(tips))
	for _, tip := range tips {
		if tip != "" && exec.Command("git", append(safeDirArgs(localDir), "-C", localDir, "cat-file", "-e", tip+"^{commit}")...).Run() == nil {
			known = append(known, tip)
		}
	}
	args := []string{"bundle", "create", path, ref}
	if len(known) > 0 {
		args = append(args, "--not")
		args = append(args, known...)
	}
	if out, err := gitOutput(localDir, args...); err != nil {
		// Nothing to send: every commit is already covered by the prerequisites.
		if strings.Contains(err.Error(), "empty bundle") || strings.Contains(out, "empty bundle") {
			return "", 0, nil
		}
		return "", 0, fmt.Errorf("create the history bundle: %w", err)
	}
	fi, statErr := os.Stat(path)
	if statErr != nil {
		err = statErr
		return "", 0, err
	}
	return path, fi.Size(), nil
}

// localIdentity reads the three things an initialisation needs.
func localIdentity(dir string) (head, branch, origin string, err error) {
	out, err := gitOutput(dir, "rev-parse", "HEAD")
	if err != nil {
		return "", "", "", fmt.Errorf("%s is not a git worktree: %w", dir, err)
	}
	head = strings.TrimSpace(out)
	if out, err = gitOutput(dir, "rev-parse", "--abbrev-ref", "HEAD"); err == nil {
		branch = strings.TrimSpace(out)
		if branch == "HEAD" {
			branch = "" // detached locally too
		}
	}
	if out, err = gitOutput(dir, "config", "--get", "remote.origin.url"); err == nil {
		origin = strings.TrimSpace(out)
	}
	return head, branch, origin, nil
}

func mustReadFile(path string) []byte {
	b, _ := os.ReadFile(path)
	return b
}

// remotePathOf is the path an error message should name: the one the server
// resolved when it answered.
func remotePathOf(remote Facts, fallback string) string {
	if p := strings.TrimSpace(remote.Path); p != "" {
		return p
	}
	return fallback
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
