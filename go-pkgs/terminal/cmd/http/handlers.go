package cmdhttp

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	cmd "github.com/xhd2015/dot-pkgs/go-pkgs/terminal/cmd"
	"github.com/xhd2015/dot-pkgs/go-pkgs/terminal/cmd/models"
	cmdtypes "github.com/xhd2015/dot-pkgs/go-pkgs/terminal/cmd/types"
)

type handler struct {
	engine *cmd.Engine
}

func targetFromQuery(r *http.Request) (models.Target, error) {
	q := r.URL.Query()
	raw := strings.TrimSpace(q.Get("sessionId"))
	var id int64
	if raw != "" {
		parsed, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || parsed <= 0 {
			return models.Target{}, fmt.Errorf("sessionId must be an internal session id (a positive integer), got %q", raw)
		}
		id = parsed
	}
	return models.Target{SessionID: id, Dir: q.Get("dir")}, nil
}

func targetFromBody(sessionID int64, dir string) models.Target {
	return models.Target{SessionID: sessionID, Dir: dir}
}

func decodeBody(r *http.Request, dest any) error {
	return json.NewDecoder(io.LimitReader(r.Body, cmdtypes.BodyMax)).Decode(dest)
}

func (h *handler) startRun(w http.ResponseWriter, r *http.Request) {
	var body models.StartRunRequest
	if err := decodeBody(r, &body); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	meta, err := h.engine.StartWithLifetime(r.Context(), targetFromBody(body.SessionID, body.Dir), body.Command, body.Cwd, body.Tab, body.Lifetime)
	if err != nil {
		writeEngineError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, meta)
}

func (h *handler) readRun(w http.ResponseWriter, r *http.Request) {
	target, err := targetFromQuery(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	q := r.URL.Query()
	cursor, _ := strconv.ParseInt(strings.TrimSpace(q.Get("cursor")), 10, 64)
	chunk, err := h.engine.Read(r.Context(), target, q.Get("runId"), cursor)
	if err != nil {
		writeEngineError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, chunk)
}

func (h *handler) stop(w http.ResponseWriter, r *http.Request) {
	var body models.StopRunRequest
	if err := decodeBody(r, &body); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	meta, err := h.engine.Stop(r.Context(), targetFromBody(body.SessionID, body.Dir), body.RunID)
	if err != nil {
		writeEngineError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, meta)
}

func (h *handler) input(w http.ResponseWriter, r *http.Request) {
	var body models.InputRequest
	if err := decodeBody(r, &body); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	meta, err := h.engine.Input(r.Context(), targetFromBody(body.SessionID, body.Dir), body.RunID, body.Data)
	if err != nil {
		writeEngineError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, meta)
}

// lifetime changes what a live run's exit means: attached stops with this
// server, detached keeps going and the next server adopts it.
func (h *handler) lifetime(w http.ResponseWriter, r *http.Request) {
	var body models.SetLifetimeRequest
	if err := decodeBody(r, &body); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	meta, err := h.engine.SetLifetime(r.Context(), targetFromBody(body.SessionID, body.Dir), body.RunID, body.Lifetime)
	if err != nil {
		writeEngineError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, meta)
}

func (h *handler) commands(w http.ResponseWriter, r *http.Request) {
	target, err := targetFromQuery(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	q := r.URL.Query()
	catalog, err := h.engine.Commands(r.Context(), target, q.Get("cwd"), q.Get("tab"))
	if err != nil {
		writeEngineError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, catalog)
}

func (h *handler) history(w http.ResponseWriter, r *http.Request) {
	target, err := targetFromQuery(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	items, err := h.engine.History(r.Context(), target)
	if err != nil {
		writeEngineError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, items)
}

func (h *handler) suggest(w http.ResponseWriter, r *http.Request) {
	target, err := targetFromQuery(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	q := r.URL.Query()
	offset, _ := strconv.Atoi(q.Get("offset"))
	limit, _ := strconv.Atoi(q.Get("limit"))
	cd := q.Get("cd") == "1" || q.Get("cd") == "true"
	page, err := h.engine.Suggest(r.Context(), target, q.Get("q"), offset, limit, cd, q.Get("cwd"), q.Get("tab"))
	if err != nil {
		writeEngineError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, page)
}

func (h *handler) clearRuns(w http.ResponseWriter, r *http.Request) {
	target, err := targetFromQuery(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	catalog, err := h.engine.Clear(r.Context(), target, r.URL.Query().Get("tab"))
	if err != nil {
		writeEngineError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, catalog)
}

func (h *handler) cwd(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		target, err := targetFromQuery(r)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		view, err := h.engine.Cwd(r.Context(), target, r.URL.Query().Get("cwd"))
		if err != nil {
			writeEngineError(w, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, view)
	case http.MethodPut:
		var body models.SetCwdRequest
		if err := decodeBody(r, &body); err != nil {
			http.Error(w, "invalid request body", http.StatusBadRequest)
			return
		}
		target := targetFromBody(body.SessionID, body.Dir)
		if body.SessionID == 0 && strings.TrimSpace(body.Dir) == "" {
			queryTarget, err := targetFromQuery(r)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			target = queryTarget
		}
		view, err := h.engine.SetCwd(r.Context(), target, body.Path, body.Main, body.Cwd)
		if err != nil {
			writeEngineError(w, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, view)
	default:
		writeAPIError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}
