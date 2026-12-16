package pprof

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Client targets one server. BaseURL includes any application mount path.
// Optional headers and the bearer token apply to every request.
type Client struct {
	BaseURL     string
	Paths       Paths
	HTTPClient  *http.Client
	Header      http.Header
	BearerToken string
	Command     string // CLI invocation to include in error messages
}

// Request describes one CLI action after the caller parses its options.
type Request struct {
	Action  string
	Seconds string
	Out     string
}

// Validate checks action-specific options before a caller resolves its target.
func (r Request) Validate() error {
	_, err := r.seconds()
	return err
}

func (r Request) seconds() (int, error) {
	if !slices.Contains(Actions(), r.Action) {
		return 0, fmt.Errorf("unknown pprof subcommand: %s", r.Action)
	}
	if r.Out != "" && !WritesFile(r.Action) {
		return 0, fmt.Errorf("--out is unavailable for %s", r.Action)
	}
	if Timed(r.Action) {
		if isMemoryProfile(r.Action) && r.Seconds == "" {
			return 0, nil
		}
		return durationSeconds(r.Action, r.Seconds)
	}
	if r.Seconds != "" {
		return 0, fmt.Errorf("--seconds is unavailable for %s", r.Action)
	}
	return 0, nil
}

// Run inspects or changes the switch, or retrieves a capture. Profile files
// replace the destination only after the entire response has been written.
func (c Client) Run(ctx context.Context, r Request, stdout io.Writer) error {
	seconds, err := r.seconds()
	if err != nil {
		return err
	}
	if err := c.Paths.validate(); err != nil {
		return err
	}

	command := c.Command
	if command == "" {
		command = "server pprof"
	}
	method := http.MethodGet
	var body []byte
	switch r.Action {
	case "enable":
		method, body = http.MethodPut, []byte(`{"enabled":true}`)
	case "disable":
		method, body = http.MethodPut, []byte(`{"enabled":false}`)
	}
	enabled, err := c.status(ctx, method, body)
	if err != nil {
		return err
	}
	switch r.Action {
	case "status", "enable", "disable":
		state := "disabled"
		if enabled {
			state = "enabled"
		}
		_, err := fmt.Fprintln(stdout, "pprof:", state)
		return err
	}
	if !enabled {
		return fmt.Errorf("pprof is disabled. Run '%s enable' for the target server", command)
	}

	name := r.Action
	if name == "cpu" {
		name = "profile"
	}
	path := c.Paths.CapturePath(name)
	var query url.Values
	if seconds > 0 {
		query = url.Values{"seconds": {strconv.Itoa(seconds)}}
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(seconds+30)*time.Second)
	defer cancel()
	resp, err := c.send(ctx, http.MethodGet, path, query, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if r.Action == "cmdline" {
		data, err := io.ReadAll(resp.Body)
		if err != nil {
			return fmt.Errorf("read process command line: %w", err)
		}
		if !bytes.HasSuffix(data, []byte("\n")) {
			data = append(data, '\n')
		}
		_, err = stdout.Write(data)
		return err
	}
	out := r.Out
	if out == "" {
		out = defaultOutput(r.Action)
	}
	if err := download(ctx, resp.Body, out); err != nil {
		return err
	}
	_, err = fmt.Fprintln(stdout, "wrote", out)
	return err
}

func defaultOutput(action string) string {
	if action == "trace" {
		return "trace.out"
	}
	return action + ".pb.gz"
}

func (c Client) status(ctx context.Context, method string, body []byte) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	resp, err := c.send(ctx, method, c.Paths.ControlPath(), nil, body)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4097))
	if err != nil {
		return false, fmt.Errorf("read pprof status: %w", err)
	}
	if len(data) > 4096 {
		return false, fmt.Errorf("pprof status response exceeds 4096 bytes")
	}
	var status struct {
		Enabled *bool `json:"enabled"`
	}
	if err := json.Unmarshal(data, &status); err != nil {
		return false, fmt.Errorf("decode pprof status: %w", err)
	}
	if status.Enabled == nil {
		return false, fmt.Errorf("pprof status response is missing enabled")
	}
	return *status.Enabled, nil
}

func (c Client) send(ctx context.Context, method, path string, query url.Values, body []byte) (*http.Response, error) {
	target, err := url.Parse(c.BaseURL)
	if err != nil || target.Hostname() == "" ||
		(target.Scheme != "http" && target.Scheme != "https") ||
		target.User != nil || target.RawQuery != "" || target.Fragment != "" {
		return nil, fmt.Errorf("pprof server must be an HTTP(S) URL with an optional path prefix")
	}
	target.Path = strings.TrimRight(target.Path, "/") + path
	target.RawPath = ""
	target.RawQuery = query.Encode()
	req, err := http.NewRequestWithContext(ctx, method, target.String(), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header = c.Header.Clone()
	if req.Header == nil {
		req.Header = make(http.Header)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.BearerToken != "" {
		req.Header.Set("Authorization", "Bearer "+c.BearerToken)
	}
	client := http.Client{}
	if c.HTTPClient != nil {
		client = *c.HTTPClient
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return resp, nil
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	var failure struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(data, &failure) != nil || failure.Error == "" {
		failure.Error = strings.TrimSpace(string(data))
	}
	return nil, fmt.Errorf("%s %s returned HTTP %d: %s", method, target, resp.StatusCode, failure.Error)
}

func download(ctx context.Context, src io.Reader, out string) error {
	file, err := os.CreateTemp(filepath.Dir(out), ".pprof-*")
	if err != nil {
		return fmt.Errorf("create temporary download for %s: %w", out, err)
	}
	defer os.Remove(file.Name())
	_, copyErr := io.Copy(file, src)
	closeErr := file.Close()
	if copyErr != nil {
		return fmt.Errorf("write %s: %w", out, copyErr)
	}
	if closeErr != nil {
		return fmt.Errorf("close %s: %w", out, closeErr)
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("download %s: %w", out, err)
	}
	if err := os.Rename(file.Name(), out); err != nil {
		return fmt.Errorf("replace %s: %w", out, err)
	}
	return nil
}
