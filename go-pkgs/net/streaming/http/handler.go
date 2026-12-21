// Package http is the SSE access layer of the streaming framework. It owns
// HTTP framing, subscription query resolution hooks, heartbeats, deadlines,
// and per-connection transform hooks; it knows no product channel names.
package http

import (
	"encoding/json"
	"fmt"
	"io"
	stdhttp "net/http"
	"strings"
	"time"

	"github.com/xhd2015/dot-pkgs/go-pkgs/net/streaming/core"
	"github.com/xhd2015/dot-pkgs/go-pkgs/net/streaming/models"
	"github.com/xhd2015/dot-pkgs/go-pkgs/net/streaming/types"
)

const (
	DefaultHeartbeat   = 15 * time.Second
	DefaultWriteWindow = 100 * time.Second
)

// Options configures the SSE handler.
type Options struct {
	Heartbeat   time.Duration
	WriteWindow time.Duration
	// ResolveSubscriptions maps an HTTP request to the channels and cursors to
	// subscribe to. A nil resolver uses the generic ?channels=&cursors= query.
	ResolveSubscriptions func(r *stdhttp.Request) ([]models.Subscription, error)
	// TransformFrame may rewrite one frame per connection (for example host
	// mapping). Revision, base and streamId must be preserved.
	TransformFrame func(r *stdhttp.Request, sub models.Subscription, frame models.Frame) (models.Frame, error)
	// BindSubscriber, when set, runs after the subscriber is attached and
	// before headers are written. It may bind extra producer interest such as
	// watch ids; the returned cleanup runs before the subscriber is closed.
	BindSubscriber func(r *stdhttp.Request, sub *core.Subscriber, subs []models.Subscription) (func(), error)
	// WriteError overrides the error response written before the stream begins.
	WriteError func(w stdhttp.ResponseWriter, r *stdhttp.Request, err error)
}

type handler struct {
	hub  *core.Hub
	opts Options
}

// NewHandler returns one SSE handler over a Hub.
func NewHandler(hub *core.Hub, opts Options) stdhttp.Handler {
	if opts.Heartbeat == 0 {
		opts.Heartbeat = DefaultHeartbeat
	}
	if opts.WriteWindow == 0 {
		opts.WriteWindow = DefaultWriteWindow
	}
	if opts.ResolveSubscriptions == nil {
		opts.ResolveSubscriptions = defaultResolveSubscriptions
	}
	if opts.WriteError == nil {
		opts.WriteError = func(w stdhttp.ResponseWriter, r *stdhttp.Request, err error) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(stdhttp.StatusBadRequest)
			_, _ = fmt.Fprintf(w, `{"error":%q}`, err.Error())
		}
	}
	return &handler{hub: hub, opts: opts}
}

func defaultResolveSubscriptions(r *stdhttp.Request) ([]models.Subscription, error) {
	raw := strings.TrimSpace(r.URL.Query().Get("channels"))
	var names []string
	if raw == "" {
		return nil, core.ErrNoChannels
	}
	for _, part := range strings.Split(raw, ",") {
		name := strings.TrimSpace(part)
		if name == "" {
			continue
		}
		names = append(names, name)
	}
	if len(names) == 0 {
		return nil, core.ErrNoChannels
	}
	cursors, err := DecodeCursors(r.URL.Query().Get("cursors"))
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	subs := make([]models.Subscription, 0, len(names))
	for _, name := range names {
		if seen[name] {
			continue
		}
		seen[name] = true
		subs = append(subs, models.Subscription{
			Name:    name,
			Channel: types.ChannelName(name),
			Cursor:  CursorFor(cursors, name),
		})
	}
	return subs, nil
}

func (h *handler) ServeHTTP(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	subs, err := h.opts.ResolveSubscriptions(r)
	if err != nil {
		h.opts.WriteError(w, r, err)
		return
	}
	sub, plans, err := h.hub.Subscribe(subs)
	if err != nil {
		h.opts.WriteError(w, r, err)
		return
	}
	defer sub.Close()
	if h.opts.BindSubscriber != nil {
		cleanup, bindErr := h.opts.BindSubscriber(r, sub, subs)
		if bindErr != nil {
			if cleanup != nil {
				cleanup()
			}
			h.opts.WriteError(w, r, bindErr)
			return
		}
		if cleanup != nil {
			defer cleanup()
		}
	}

	header := w.Header()
	header.Set("Content-Type", "text/event-stream")
	header.Set("Cache-Control", "no-store")
	header.Set("Connection", "keep-alive")
	header.Set("X-Accel-Buffering", "no")
	header.Set("X-Content-Type-Options", "nosniff")

	controller := stdhttp.NewResponseController(w)
	renew := func() { _ = controller.SetWriteDeadline(time.Now().Add(h.opts.WriteWindow)) }
	flusher, _ := w.(stdhttp.Flusher)
	renew()
	w.WriteHeader(stdhttp.StatusOK)
	if flusher != nil {
		flusher.Flush()
	}

	subByChannel := make(map[types.ChannelName]models.Subscription, len(plans))
	for _, p := range plans {
		subByChannel[types.ChannelName(p.Subscription.Channel)] = p.Subscription
		for _, f := range p.Frames {
			if err := h.writeFrame(w, r, p.Subscription, f); err != nil {
				return
			}
			if flusher != nil {
				flusher.Flush()
			}
		}
	}

	var heartbeatC <-chan time.Time
	var ticker *time.Ticker
	if h.opts.Heartbeat > 0 {
		ticker = time.NewTicker(h.opts.Heartbeat)
		defer ticker.Stop()
		heartbeatC = ticker.C
	}

	for {
		select {
		case <-r.Context().Done():
			return
		case <-sub.Wake():
			for _, f := range sub.Take() {
				spec, ok := subByChannel[types.ChannelName(f.Channel)]
				if !ok {
					continue
				}
				if err := h.writeFrame(w, r, spec, f); err != nil {
					return
				}
				if flusher != nil {
					flusher.Flush()
				}
			}
		case <-heartbeatC:
			renew()
			if _, err := io.WriteString(w, ": keepalive\n\n"); err != nil {
				return
			}
			if flusher != nil {
				flusher.Flush()
			}
		}
	}
}

func frameJSON(f models.Frame) ([]byte, error) {
	return json.Marshal(f)
}

func (h *handler) writeFrame(w stdhttp.ResponseWriter, r *stdhttp.Request, sub models.Subscription, frame models.Frame) error {
	frame.V = types.ProtocolVersion
	frame.Channel = sub.Name
	if frame.Kind == types.KindSnapshot && frame.Reason == "" {
		frame.Reason = types.ReasonInitial
	}
	if h.opts.TransformFrame != nil {
		next, err := h.opts.TransformFrame(r, sub, frame)
		if err != nil {
			return err
		}
		frame = next
		frame.V = types.ProtocolVersion
		frame.Channel = sub.Name
	}
	raw, err := frameJSON(frame)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "id: %d\nevent: %s\ndata: %s\n\n", frame.Rev, sub.Name, raw)
	return err
}
