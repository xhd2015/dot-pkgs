package core

import (
	"sync"

	"github.com/xhd2015/dot-pkgs/go-pkgs/net/streaming/models"
	"github.com/xhd2015/dot-pkgs/go-pkgs/net/streaming/types"
)

// Hub is the one registry of channels. It knows nothing about HTTP or domain
// models; consumers create channels with a Codec, publish documents, and
// subscribe with cursors.
type Hub struct {
	mu       sync.Mutex
	opts     Options
	channels map[types.ChannelName]*Channel
}

// NewHub builds a hub with its lookback/queue/clock options.
func NewHub(opts Options) *Hub {
	return &Hub{
		opts:     opts.defaults(),
		channels: map[types.ChannelName]*Channel{},
	}
}

// CreateChannel registers a channel. Creating the same channel again returns
// the existing channel and installs the codec when it was empty.
func (h *Hub) CreateChannel(name types.ChannelName, codec Codec) *Channel {
	h.mu.Lock()
	defer h.mu.Unlock()
	ch := h.channels[name]
	if ch == nil {
		ch = newChannel(h, name)
		h.channels[name] = ch
	}
	if codec != nil {
		ch.mu.Lock()
		ch.codec = codec
		ch.mu.Unlock()
	}
	return ch
}

// Channel looks up an existing channel.
func (h *Hub) Channel(name types.ChannelName) *Channel {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.channels[name]
}

func (h *Hub) ensureChannel(name types.ChannelName) *Channel {
	h.mu.Lock()
	defer h.mu.Unlock()
	ch := h.channels[name]
	if ch == nil {
		ch = newChannel(h, name)
		h.channels[name] = ch
	}
	return ch
}

// OnFirst registers the callback invoked when a channel's subscriber count
// moves from zero to one.
func (h *Hub) OnFirst(name types.ChannelName, fn func()) {
	ch := h.ensureChannel(name)
	ch.mu.Lock()
	ch.onFirst = fn
	ch.mu.Unlock()
}

// OnLast registers the callback invoked when a channel's last subscriber
// leaves.
func (h *Hub) OnLast(name types.ChannelName, fn func()) {
	ch := h.ensureChannel(name)
	ch.mu.Lock()
	ch.onLast = fn
	ch.mu.Unlock()
}

// Count reports the current subscriber count of a channel.
func (h *Hub) Count(name types.ChannelName) int {
	ch := h.Channel(name)
	if ch == nil {
		return 0
	}
	return ch.subscriberCount()
}

// Subscribe attaches one subscriber to all requested channels and returns the
// initial delivery plan for each subscription. Resolving a cursor and
// attaching are atomic per channel, so no publish is lost between them.
func (h *Hub) Subscribe(subs []models.Subscription) (*Subscriber, []models.Plan, error) {
	if len(subs) == 0 {
		return nil, nil, ErrNoChannels
	}
	channels := make([]*Channel, len(subs))
	for i, spec := range subs {
		ch := h.Channel(spec.Channel)
		if ch == nil {
			return nil, nil, ErrUnknownChannel
		}
		channels[i] = ch
	}
	sub := newSubscriber(h)
	var firstFns []func()
	plans := make([]models.Plan, 0, len(subs))
	for i, spec := range subs {
		frames, first := channels[i].attach(sub, spec.Cursor)
		if first != nil {
			firstFns = append(firstFns, first)
		}
		plans = append(plans, models.Plan{Subscription: spec, Frames: frames})
	}
	for _, fn := range firstFns {
		fn()
	}
	return sub, plans, nil
}

func (h *Hub) closeSubscriber(s *Subscriber) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	channels := append([]types.ChannelName(nil), s.channels...)
	s.mu.Unlock()
	var lastFns []func()
	for _, name := range channels {
		ch := h.Channel(name)
		if ch == nil {
			continue
		}
		if fn := ch.detach(s); fn != nil {
			lastFns = append(lastFns, fn)
		}
	}
	for _, fn := range lastFns {
		fn()
	}
}
