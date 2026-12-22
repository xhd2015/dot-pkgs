package models

import "github.com/xhd2015/dot-pkgs/go-pkgs/terminal/cmd/types"

// Target identifies who owns a transcript: an internal agent session, or a
// directory for tabs that belong to a checkout instead of a session.
type Target struct {
	SessionID int64
	Dir       string
}

// Scope is the resolved storage and execution identity of a target. Key names
// the on-disk transcript directory. FixedDir is set for directory-keyed scopes;
// session-keyed scopes resolve their workspace lazily through the host.
type Scope struct {
	Key        string
	SessionKey string
	FixedDir   string
	Target     Target
}

// RunMeta is what a run knows about itself. It is written to meta.json at
// start and rewritten at exit.
type RunMeta struct {
	RunID      string          `json:"runId"`
	Command    string          `json:"command"`
	Cwd        string          `json:"cwd"`
	CwdDisplay string          `json:"cwdDisplay,omitempty"`
	StartedAt  string          `json:"startedAt"`
	EndedAt    string          `json:"endedAt,omitempty"`
	Status     types.RunStatus `json:"status"`
	ExitCode   int             `json:"exitCode"`
	PID        int             `json:"pid,omitempty"`
	Truncated  bool            `json:"truncated,omitempty"`
	Error      string          `json:"error,omitempty"`
	// TtyInput is true while this run's terminal accepts input from the Cmd
	// tab. It is computed from the live process and never written to meta.json.
	TtyInput bool `json:"ttyInput,omitempty"`
	// Tab is the Cmd tab that started the run. Empty means a run recorded
	// before tabs were told apart: it belongs to the first tab.
	Tab string `json:"tab,omitempty"`
	// Lifetime is how long this run may live: "detached" keeps it running
	// after the server exits. Empty means attached, the default every run
	// recorded before this field existed had.
	Lifetime string `json:"lifetime,omitempty"`
	// Adopted is true for a detached run this server picked up from the host
	// that kept it alive: the reader sees that it is not one it started.
	Adopted bool `json:"adopted,omitempty"`
}

// RunChunk is one poll's answer: everything after the caller's cursor, plus the
// run's current status.
type RunChunk struct {
	RunMeta
	Cursor int64  `json:"cursor"`
	Chunk  string `json:"chunk"`
	Size   int64  `json:"size"`
}

// CatalogItem is one palette row: a recent run, a shell history entry, a
// workspace-declared command, or a path completion.
type CatalogItem struct {
	Command  string          `json:"command"`
	Source   string          `json:"source"`
	Detail   string          `json:"detail,omitempty"`
	RunID    string          `json:"runId,omitempty"`
	Status   types.RunStatus `json:"status,omitempty"`
	ExitCode int             `json:"exitCode,omitempty"`
	At       string          `json:"at,omitempty"`
	Tab      string          `json:"tab,omitempty"`
	// Lifetime, Adopted and PID describe the run behind a recent row, so the
	// card can show and change the lifetime the run actually has.
	Lifetime string `json:"lifetime,omitempty"`
	Adopted  bool   `json:"adopted,omitempty"`
	PID      int    `json:"pid,omitempty"`
	LastUsed string `json:"lastUsed,omitempty"`
	Score    int    `json:"score,omitempty"`
	Spans    []Span `json:"spans,omitempty"`
}

// Catalog is the palette's server-side half.
type Catalog struct {
	Recent   []CatalogItem `json:"recent"`
	History  []CatalogItem `json:"history"`
	Commands []CatalogItem `json:"commands"`
	Cwd      *CwdView      `json:"cwd,omitempty"`
}

// SuggestPage is one page of ranked suggestions.
type SuggestPage struct {
	Items      []CatalogItem `json:"items"`
	Offset     int           `json:"offset"`
	Limit      int           `json:"limit"`
	Total      int           `json:"total"`
	Candidates int           `json:"candidates"`
	Q          string        `json:"q,omitempty"`
}

// Span is a run of text in a suggestion; matched runes are highlighted.
type Span struct {
	Text    string `json:"text"`
	Matched bool   `json:"matched"`
}

// CwdItem is one remembered working directory.
type CwdItem struct {
	Path    string `json:"path"`
	Display string `json:"display"`
}

// CwdView is the cwd chip and its recent directories.
//
// Available is whether the directory exists right now. The Cmd API never
// substitutes another directory for a chosen one that has gone: Cwd is the
// directory the request uses, and this flag is how the reader learns it cannot
// be used.
type CwdView struct {
	Cwd       string    `json:"cwd"`
	Display   string    `json:"display"`
	Available bool      `json:"available"`
	Recent    []CwdItem `json:"recent"`
}

// CwdState is the persisted cwd.json shape.
type CwdState struct {
	Cwd    string   `json:"cwd"`
	Recent []string `json:"recent"`
}
