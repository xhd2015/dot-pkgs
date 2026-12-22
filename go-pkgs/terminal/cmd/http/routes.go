package cmdhttp

import (
	"net/http"
	"strings"

	cmd "github.com/xhd2015/dot-pkgs/go-pkgs/terminal/cmd"
)

// Routes names where one Engine's HTTP and WebSocket endpoints are mounted.
type Routes struct {
	// API is the prefix for the JSON endpoints, e.g. "/api/cmd".
	API string
	// WS is the WebSocket path for attaching to a run's terminal,
	// e.g. "/ws/cmd/terminal".
	WS string
}

// DefaultRoutes is the canonical route set new consumers mount.
func DefaultRoutes() Routes {
	return Routes{API: "/api/cmd", WS: "/ws/cmd/terminal"}
}

// Register mounts the Cmd HTTP/WS adapter on mux.
func Register(mux *http.ServeMux, engine *cmd.Engine, routes Routes) {
	if routes.API == "" {
		routes.API = DefaultRoutes().API
	}
	if routes.WS == "" {
		routes.WS = DefaultRoutes().WS
	}
	api := strings.TrimRight(routes.API, "/")
	h := &handler{engine: engine}

	mux.HandleFunc("GET "+api+"/commands", h.commands)
	mux.HandleFunc("GET "+api+"/history", h.history)
	mux.HandleFunc("GET "+api+"/suggest", h.suggest)
	mux.HandleFunc("GET "+api+"/run", h.readRun)
	mux.HandleFunc("POST "+api+"/run", h.startRun)
	mux.HandleFunc("POST "+api+"/input", h.input)
	mux.HandleFunc("POST "+api+"/stop", h.stop)
	mux.HandleFunc("POST "+api+"/lifetime", h.lifetime)
	mux.HandleFunc("DELETE "+api+"/runs", h.clearRuns)
	mux.HandleFunc(api+"/cwd", h.cwd)
	mux.HandleFunc(routes.WS, h.terminalWS)
}
