package cmdhttp

import (
	"encoding/json"
	"errors"
	"net/http"

	cmd "github.com/xhd2015/dot-pkgs/go-pkgs/terminal/cmd"
	"github.com/xhd2015/dot-pkgs/go-pkgs/terminal/cmd/models"
	cmdtypes "github.com/xhd2015/dot-pkgs/go-pkgs/terminal/cmd/types"
)

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// writeAPIError writes the JSON error body used by method-not-allowed answers,
// matching the session-cmd contract.
func writeAPIError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(models.ErrorResponse{Error: msg})
}

// writeEngineError maps an engine error kind to the HTTP status the Cmd
// endpoints have always answered with, and prints the message as plain text.
func writeEngineError(w http.ResponseWriter, err error) {
	var ce *cmd.Error
	if errors.As(err, &ce) {
		status := http.StatusInternalServerError
		switch ce.Kind {
		case cmdtypes.ErrorKindBadRequest:
			status = http.StatusBadRequest
		case cmdtypes.ErrorKindNotFound:
			status = http.StatusNotFound
		case cmdtypes.ErrorKindConflict:
			status = http.StatusConflict
		case cmdtypes.ErrorKindInternal:
			status = http.StatusInternalServerError
		}
		http.Error(w, ce.Message, status)
		return
	}
	http.Error(w, err.Error(), http.StatusInternalServerError)
}
