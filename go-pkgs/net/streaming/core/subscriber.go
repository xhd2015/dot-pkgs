package core

import (
	"sort"
	"sync"

	"github.com/xhd2015/dot-pkgs/go-pkgs/net/streaming/models"
	"github.com/xhd2015/dot-pkgs/go-pkgs/net/streaming/types"
)

type channelQueue struct {
	frames []models.Frame
	bytes  int
}

// Subscriber is one client's per-channel delivery queues. A channel queue is
// kept in revision order; when it exceeds its budget it is replaced by a
// current snapshot so a slow reader never receives a patch across a gap.
type Subscriber struct {
	hub      *Hub
	mu       sync.Mutex
	queues   map[types.ChannelName]*channelQueue
	channels []types.ChannelName
	wake     chan struct{}
	closed   bool
}

func newSubscriber(h *Hub) *Subscriber {
	return &Subscriber{
		hub:    h,
		queues: map[types.ChannelName]*channelQueue{},
		wake:   make(chan struct{}, 1),
	}
}

func (s *Subscriber) registerChannel(name types.ChannelName) {
	s.mu.Lock()
	if _, ok := s.queues[name]; !ok {
		s.queues[name] = &channelQueue{}
		s.channels = append(s.channels, name)
	}
	s.mu.Unlock()
}

func (s *Subscriber) offer(ch types.ChannelName, frame, overflow models.Frame, maxFrames, maxBytes int) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	q := s.queues[ch]
	if q == nil {
		q = &channelQueue{}
		s.queues[ch] = q
		s.channels = append(s.channels, ch)
	}
	q.frames = append(q.frames, frame)
	q.bytes += frameSize(frame)
	if (maxFrames > 0 && len(q.frames) > maxFrames) || (maxBytes > 0 && q.bytes > maxBytes) {
		q.frames = []models.Frame{cloneFrame(overflow)}
		q.bytes = frameSize(overflow)
	}
	s.mu.Unlock()
	s.signal()
}

// Wake is signalled when Take may return frames.
func (s *Subscriber) Wake() <-chan struct{} { return s.wake }

// Take returns all queued frames in per-channel revision order and clears the
// queues.
func (s *Subscriber) Take() []models.Frame {
	s.mu.Lock()
	defer s.mu.Unlock()
	total := 0
	for _, q := range s.queues {
		total += len(q.frames)
	}
	if total == 0 {
		return nil
	}
	names := append([]types.ChannelName(nil), s.channels...)
	sort.Slice(names, func(i, j int) bool { return names[i] < names[j] })
	out := make([]models.Frame, 0, total)
	for _, name := range names {
		q := s.queues[name]
		if q == nil || len(q.frames) == 0 {
			continue
		}
		out = append(out, q.frames...)
		q.frames = nil
		q.bytes = 0
	}
	return out
}

// Close detaches the subscriber from every subscribed channel.
func (s *Subscriber) Close() {
	if s == nil {
		return
	}
	s.hub.closeSubscriber(s)
}

func (s *Subscriber) signal() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *Subscriber) markClosed() {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
}
