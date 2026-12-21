package cmdhttp

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/gorilla/websocket"

	cmdtypes "github.com/xhd2015/dot-pkgs/go-pkgs/terminal/cmd/types"
)

var terminalUpgrader = websocket.Upgrader{}

// terminalWS attaches a TerminalView to one live Cmd run's pty.
//
// It speaks the subset of the terminal websocket the shared xterm component
// uses: binary frames carry raw pty output (backlog first), raw text frames are
// keystrokes into the same input queue as the line input bar, JSON
// {"type":"resize"} resizes the pty, and JSON control frames such as
// detach_keep are ignored. Closing the socket only detaches: the run keeps
// running until Stop or its own exit.
func (h *handler) terminalWS(w http.ResponseWriter, r *http.Request) {
	if !websocket.IsWebSocketUpgrade(r) {
		http.Error(w, "websocket upgrade required", http.StatusBadRequest)
		return
	}
	target, err := targetFromQuery(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	runID := strings.TrimSpace(r.URL.Query().Get("runId"))
	if err := h.engine.ValidateTerminal(r.Context(), target, runID); err != nil {
		writeEngineError(w, err)
		return
	}
	conn, err := terminalUpgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	att, ok := h.engine.AttachTerminal(runID)
	if !ok {
		_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"session_state","status":"exited"}`))
		_ = conn.Close()
		return
	}
	defer att.Close()
	defer conn.Close()

	ctx := r.Context()
	_ = conn.SetReadDeadline(time.Now().Add(cmdtypes.TerminalIdle))
	conn.SetPongHandler(func(string) error {
		return conn.SetReadDeadline(time.Now().Add(cmdtypes.TerminalIdle))
	})
	readerDone := make(chan struct{})
	go func() {
		defer close(readerDone)
		defer conn.Close()
		for {
			messageType, message, err := conn.ReadMessage()
			if err != nil {
				return
			}
			if messageType == websocket.TextMessage {
				var ctl struct {
					Type string `json:"type"`
					Cols int    `json:"cols"`
					Rows int    `json:"rows"`
				}
				if json.Unmarshal(message, &ctl) == nil && ctl.Type != "" {
					if ctl.Type == "resize" {
						_ = att.Resize(ctl.Cols, ctl.Rows)
					}
					continue
				}
			}
			if len(message) > 0 {
				_ = att.WriteInput(ctx, message)
			}
		}
	}()

	writeMessage := func(messageType int, data []byte) bool {
		_ = conn.SetWriteDeadline(time.Now().Add(cmdtypes.TerminalIdle))
		return conn.WriteMessage(messageType, data) == nil
	}
	for off, backlog := 0, att.Backlog(); off < len(backlog); off += cmdtypes.TerminalFrames {
		end := off + cmdtypes.TerminalFrames
		if end > len(backlog) {
			end = len(backlog)
		}
		if !writeMessage(websocket.BinaryMessage, backlog[off:end]) {
			return
		}
	}
	ping := time.NewTicker(cmdtypes.TerminalPing)
	defer ping.Stop()
	for {
		select {
		case chunk := <-att.Chunks():
			if !writeMessage(websocket.BinaryMessage, chunk) {
				return
			}
		case <-att.Done():
			if att.Finished() {
				// Flush what the pty wrote before it exited, then say so.
				for {
					select {
					case chunk := <-att.Chunks():
						if !writeMessage(websocket.BinaryMessage, chunk) {
							return
						}
						continue
					default:
					}
					break
				}
				_ = conn.SetWriteDeadline(time.Now().Add(time.Second))
				_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"session_state","status":"exited"}`))
			}
			return
		case <-ping.C:
			if err := conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(time.Second)); err != nil {
				return
			}
		case <-readerDone:
			return
		}
	}
}
