package types

// RunStatus is the state of one Cmd run.
type RunStatus string

const (
	RunStatusRunning   RunStatus = "running"
	RunStatusExited    RunStatus = "exited"
	RunStatusStopped   RunStatus = "stopped"
	RunStatusFailed    RunStatus = "failed"
	RunStatusAbandoned RunStatus = "abandoned"
)

// ErrorKind classifies an engine error so a transport adapter can choose a
// status code without parsing error text.
type ErrorKind int

const (
	ErrorKindBadRequest ErrorKind = iota
	ErrorKindNotFound
	ErrorKindConflict
	ErrorKindInternal
)
