package models

// StartRunRequest is the JSON body of POST {api}/run.
type StartRunRequest struct {
	SessionID int64  `json:"sessionId"`
	Dir       string `json:"dir"`
	Command   string `json:"command"`
	Cwd       string `json:"cwd"`
	Tab       string `json:"tab"`
	// Lifetime is how long the command may live. Empty is attached.
	Lifetime string `json:"lifetime"`
}

// ReadRunQuery is the query of GET {api}/run.
type ReadRunQuery struct {
	SessionID int64
	Dir       string
	RunID     string
	Cursor    int64
}

// StopRunRequest is the JSON body of POST {api}/stop.
type StopRunRequest struct {
	SessionID int64  `json:"sessionId"`
	Dir       string `json:"dir"`
	RunID     string `json:"runId"`
}

// InputRequest is the JSON body of POST {api}/input.
type InputRequest struct {
	SessionID int64  `json:"sessionId"`
	Dir       string `json:"dir"`
	RunID     string `json:"runId"`
	Data      string `json:"data"`
}

// SetLifetimeRequest is the JSON body of POST {api}/lifetime: how long a live
// run may live from now on.
type SetLifetimeRequest struct {
	SessionID int64  `json:"sessionId"`
	Dir       string `json:"dir"`
	RunID     string `json:"runId"`
	Lifetime  string `json:"lifetime"`
}

// SetCwdRequest is the JSON body of PUT {api}/cwd. SessionID and Dir carry
// identity when the request body names it, matching the session-cmd contract.
type SetCwdRequest struct {
	SessionID int64  `json:"sessionId"`
	Dir       string `json:"dir"`
	Path      string `json:"path"`
	Main      bool   `json:"main"`
	Cwd       string `json:"cwd"`
}

// CatalogQuery is the query of GET {api}/commands.
type CatalogQuery struct {
	SessionID int64
	Dir       string
	Cwd       string
	Tab       string
}

// SuggestQuery is the query of GET {api}/suggest.
type SuggestQuery struct {
	SessionID int64
	Dir       string
	Q         string
	Offset    int
	Limit     int
	CD        bool
	Cwd       string
	Tab       string
}

// ErrorResponse is the JSON error body used by the Cmd HTTP adapter.
type ErrorResponse struct {
	Error string `json:"error"`
}
