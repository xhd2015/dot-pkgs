package gitp2p

import (
	"encoding/json"
	"fmt"
	"net/http"
)

// sseResponse writes Server-Sent Events ("data: <json>\n\n") for the streaming
// sync endpoints: the client sees each step of an apply as it happens instead
// of one JSON document at the end.
type sseResponse struct {
	w       http.ResponseWriter
	flusher http.Flusher
}

func newSSEResponse(w http.ResponseWriter) *sseResponse {
	flusher, ok := w.(http.Flusher)
	if !ok {
		return nil
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	return &sseResponse{w: w, flusher: flusher}
}

// send writes one frame and flushes it.
func (s *sseResponse) send(data map[string]any) {
	payload, err := json.Marshal(data)
	if err != nil {
		return
	}
	fmt.Fprintf(s.w, "data: %s\n\n", payload)
	s.flusher.Flush()
}

// step reports one step of the work in progress: name identifies it and fields
// carry whatever the client needs to render a line for it.
func (s *sseResponse) step(name string, fields map[string]any) {
	data := map[string]any{"type": "step", "step": name}
	for k, v := range fields {
		data[k] = v
	}
	s.send(data)
}

// log sends one finished line for the client to print as it is: the listing
// commands render their tree server-side, so the client stays a pipe.
func (s *sseResponse) log(line string) {
	s.send(map[string]any{"type": "log", "message": line, "verbatim": true})
}

// done closes the stream with the full result document the JSON endpoints
// return.
func (s *sseResponse) done(response any) {
	s.send(map[string]any{"type": "done", "response": response})
}

// fail closes the stream with an error. conflict marks a ConflictError, which
// a client reports differently from a plain failure.
func (s *sseResponse) fail(message string, conflict bool) {
	data := map[string]any{"type": "error", "message": message}
	if conflict {
		data["conflict"] = true
	}
	s.send(data)
}
