package gitp2p

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ownerFile is where a remote worktree records which local checkout it belongs
// to. It lives inside that worktree's own git directory, so two worktrees of one
// repository (and the repository itself) never share a record, and the working
// tree stays clean.
const ownerFile = "gitp2p.json"

// Owner is the recorded claim on a remote worktree: which checkout synced into it
// and from which machine. Two agents on one Mac working in different checkouts
// cannot silently overwrite each other, and neither can two machines that happen
// to use the same path.
type Owner struct {
	Source     string `json:"source"` // absolute path of the local checkout
	OwnerID    string `json:"owner_id,omitempty"`
	Host       string `json:"host,omitempty"`
	User       string `json:"user,omitempty"`
	RecordedAt string `json:"recorded_at,omitempty"`
}

// Matches reports whether this record was written by the given checkout.
func (o *Owner) Matches(source, ownerID, host string) bool {
	if o == nil {
		return true
	}
	if o.Source != source {
		return false
	}
	if o.OwnerID != "" {
		if ownerID != "" && o.OwnerID != ownerID {
			return false
		}
		return true
	}
	// An old record may carry no host: fall back to the path alone.
	if o.Host != "" && host != "" && o.Host != host {
		return false
	}
	return true
}

// String renders the claim for an error message.
func (o *Owner) String() string {
	if o == nil {
		return "(none)"
	}
	s := o.Source
	if o.OwnerID != "" {
		s += " (owner_id " + o.OwnerID
		if o.RecordedAt != "" {
			s += ", recorded " + o.RecordedAt
		}
		s += ")"
	} else if o.Host != "" {
		s += " (host " + o.Host
		if o.RecordedAt != "" {
			s += ", recorded " + o.RecordedAt
		}
		s += ")"
	}
	return s
}

// MappingError means the remote worktree belongs to a different checkout. It is
// deliberately not a ConflictError: force does not clear it, because overwriting
// another agent's worktree is never what "make this machine win" should mean.
type MappingError struct {
	Remote string
	Owner  *Owner
	This   Owner
	// GitDir is the worktree's git directory, where the claim lives: the advice
	// to free the worktree can then name the exact file.
	GitDir string
}

func (e *MappingError) Error() string {
	return fmt.Sprintf("remote worktree is mapped to another checkout: owner %s, this %s",
		e.Owner.String(), e.This.Source)
}

// Detail renders the hint lines a CLI prints under the error.
func (e *MappingError) Detail() []string {
	return []string{
		"remote: " + e.Remote,
		"owner : " + e.Owner.String(),
		"this  : " + e.This.Source,
	}
}

// Toplevel resolves the checkout a directory belongs to: the git toplevel, which
// is the root of the *worktree*, not of the repository (that is what makes one
// agent's checkout distinct from another's).
func Toplevel(dir string) (string, error) {
	out, err := gitOutput(dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", fmt.Errorf("not inside a git checkout: %w", err)
	}
	top := strings.TrimSpace(out)
	if top == "" {
		return "", fmt.Errorf("not inside a git checkout")
	}
	return top, nil
}

// AbsGitDir reports the git directory of a checkout. For a linked worktree this
// is the per-worktree directory under the repository's .git/worktrees/, which is
// exactly the place a per-worktree record has to live.
func AbsGitDir(dir string) (string, error) {
	out, err := gitOutput(dir, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

// ReadOwner returns the claim recorded in gitDir, or nil when there is none.
func ReadOwner(gitDir string) *Owner {
	if gitDir == "" {
		return nil
	}
	b, err := os.ReadFile(filepath.Join(gitDir, ownerFile))
	if err != nil {
		return nil
	}
	var o Owner
	if err := json.Unmarshal(b, &o); err != nil || o.Source == "" {
		return nil
	}
	return &o
}

// WriteOwner records the claim on a worktree. The record is written atomically so
// a concurrent reader never sees half a file.
func WriteOwner(gitDir string, o Owner) error {
	if gitDir == "" {
		return fmt.Errorf("gitp2p: no git directory to record the mapping in")
	}
	if o.Source == "" {
		return fmt.Errorf("gitp2p: a mapping needs a source path")
	}
	if o.RecordedAt == "" {
		o.RecordedAt = time.Now().Format(time.RFC3339)
	}
	b, err := json.MarshalIndent(o, "", "  ")
	if err != nil {
		return err
	}
	path := filepath.Join(gitDir, ownerFile)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// CheckOwner reports a MappingError when the worktree already belongs to a
// different checkout. No record means free: the caller records it afterwards.
func CheckOwner(gitDir, remotePath string, this Owner) error {
	owner := ReadOwner(gitDir)
	if owner == nil || owner.Matches(this.Source, this.OwnerID, this.Host) {
		return nil
	}
	return &MappingError{Remote: remotePath, Owner: owner, This: this, GitDir: gitDir}
}
