package types

import "time"

const (
	// ChunkLimit is the most bytes one run read returns; the client keeps the
	// cursor and asks again, which keeps a chatty build from stalling a phone.
	ChunkLimit = 128 << 10
	// LogLimit caps out.log: past this the run keeps running and its output is
	// discarded, so a runaway loop cannot fill the disk.
	LogLimit = 1 << 20
	// RecentLimit is how many recent runs the palette offers.
	RecentLimit = 20
	// HistoryLimit is the shell history window kept for search.
	HistoryLimit = 20000
	// HistoryResponseLimit is how many rows the history endpoint answers with.
	HistoryResponseLimit = 500
	// SuggestLimit and SuggestMax bound one suggestion page.
	SuggestLimit = 20
	SuggestMax   = 100
	// HistoryReadMax is the tail read from a shell history file.
	HistoryReadMax = 1 << 20
	// KeepRuns and DropRuns bound on-disk run history per scope.
	KeepRuns = 150
	DropRuns = 100
	// BodyMax is the largest JSON request body accepted.
	BodyMax = 8 << 10
	// InputMax is the largest tty input accepted in one request.
	InputMax = 4 << 10
	// PathSuggestMax bounds path completion rows.
	PathSuggestMax = 40
	// CwdKeep is how many recent directories cwd.json remembers.
	CwdKeep = 12
	// PtyRows and PtyCols are the default pseudo-terminal size.
	PtyRows = 24
	PtyCols = 120

	// TabPrefix starts a Cmd tab's address (`cmd:1`).
	TabPrefix = "cmd:"
	// TabFirst also owns runs recorded before tabs carried an address.
	TabFirst = TabPrefix + "1"
	// CdMainFlag is the argument `cd` reads as "go to the main checkout".
	CdMainFlag = "--main"
)

const (
	// TerminalHistoryBytes is the raw pty history kept per live run.
	TerminalHistoryBytes = 256 << 10
	// TerminalQueue is the queued PTY chunks per attached viewer.
	TerminalQueue = 64
	// TerminalFrames is the largest binary frame sent per write.
	TerminalFrames = 64 << 10
	// TerminalPing and TerminalIdle keep a public proxy from closing an idle viewer.
	TerminalPing = 30 * time.Second
	TerminalIdle = 75 * time.Second
)
