package core

import (
	"encoding/json"
	"sync"
	"time"

	"github.com/xhd2015/dot-pkgs/go-pkgs/net/streaming/models"
	"github.com/xhd2015/dot-pkgs/go-pkgs/net/streaming/types"
)

type historyEntry struct {
	frame models.Frame
	at    time.Time
	bytes int
}

// Channel is one state document with a monotonic revision chain, a bounded
// lookback of recent patches, and its current subscribers.
type Channel struct {
	hub      *Hub
	name     types.ChannelName
	codec    Codec
	streamID types.StreamID

	mu           sync.Mutex
	rev          uint64
	doc          []byte
	snapshotRev  uint64
	history      []historyEntry
	historyBytes int
	subs         map[*Subscriber]struct{}
	onFirst      func()
	onLast       func()
}

func newChannel(h *Hub, name types.ChannelName) *Channel {
	return &Channel{
		hub:      h,
		name:     name,
		streamID: h.opts.NewStreamID(),
		subs:     map[*Subscriber]struct{}{},
	}
}

// Publish publishes a new complete document. The first publish is a snapshot;
// later publishes are patches computed by the channel's Codec, falling back to
// a snapshot when no codec is installed or the diff fails.
func (c *Channel) Publish(nextDoc []byte) (uint64, error) {
	return c.publish(nextDoc, nil, true)
}

// PublishPatch publishes a producer-supplied patch plus the new complete
// document. The document is still stored so a stale cursor can be answered
// with a snapshot.
func (c *Channel) PublishPatch(patch, nextDoc []byte) (uint64, error) {
	return c.publish(nextDoc, patch, false)
}

// PublishReset forces a snapshot at the next revision, breaking the patch
// chain for earlier cursors (they resolve to a fresh snapshot).
func (c *Channel) PublishReset(nextDoc []byte) uint64 {
	c.mu.Lock()
	next := cloneBytes(nextDoc)
	c.rev++
	c.doc = next
	c.snapshotRev = c.rev
	c.history = nil
	c.historyBytes = 0
	frame := c.snapshotFrameLocked(types.ReasonReset)
	subs, overflow := c.fanoutLocked(frame)
	c.mu.Unlock()
	c.fanout(subs, frame, overflow)
	return c.rev
}

func (c *Channel) publish(nextDoc, explicitPatch []byte, useCodec bool) (uint64, error) {
	c.mu.Lock()
	next := cloneBytes(nextDoc)
	var frame models.Frame
	if c.rev == 0 || c.doc == nil {
		c.rev = 1
		c.doc = next
		c.snapshotRev = c.rev
		c.history = nil
		c.historyBytes = 0
		frame = c.snapshotFrameLocked(types.ReasonInitial)
	} else {
		c.rev++
		var patch []byte
		if explicitPatch != nil {
			patch = cloneBytes(explicitPatch)
			frame = c.patchFrameLocked(c.rev-1, patch)
		} else if useCodec && c.codec != nil {
			diff, err := c.codec.Diff(c.doc, next)
			if err != nil {
				c.doc = next
				c.snapshotRev = c.rev
				c.history = nil
				c.historyBytes = 0
				frame = c.snapshotFrameLocked(types.ReasonFallback)
			} else {
				frame = c.patchFrameLocked(c.rev-1, diff)
			}
		} else {
			c.doc = next
			c.snapshotRev = c.rev
			c.history = nil
			c.historyBytes = 0
			frame = c.snapshotFrameLocked(types.ReasonReset)
		}
		if frame.Kind == types.KindPatch {
			c.doc = next
			c.appendHistoryLocked(frame)
			c.trimLocked(c.hub.opts.Now())
		}
	}
	subs, overflow := c.fanoutLocked(frame)
	c.mu.Unlock()
	c.fanout(subs, frame, overflow)
	return c.rev, nil
}

func (c *Channel) appendHistoryLocked(frame models.Frame) {
	now := c.hub.opts.Now()
	e := historyEntry{frame: frame, at: now, bytes: frameSize(frame)}
	c.history = append(c.history, e)
	c.historyBytes += e.bytes
}

func (c *Channel) trimLocked(now time.Time) {
	lookback := c.hub.opts.Lookback
	maxBytes := c.hub.opts.MaxLookbackBytes
	cut := 0
	if lookback > 0 {
		oldest := now.Add(-lookback)
		for cut < len(c.history) && c.history[cut].at.Before(oldest) {
			cut++
		}
	}
	if cut > 0 {
		for i := 0; i < cut; i++ {
			c.historyBytes -= c.history[i].bytes
		}
		c.history = append([]historyEntry(nil), c.history[cut:]...)
	}
	if maxBytes > 0 {
		for len(c.history) > 0 && c.historyBytes > maxBytes {
			c.historyBytes -= c.history[0].bytes
			c.history = c.history[1:]
		}
	}
	if len(c.history) == 0 {
		c.history = nil
		c.historyBytes = 0
	}
}

func (c *Channel) snapshotFrameLocked(reason types.Reason) models.Frame {
	return models.Frame{
		V:        types.ProtocolVersion,
		Kind:     types.KindSnapshot,
		Channel:  string(c.name),
		StreamID: c.streamID,
		Rev:      c.rev,
		Reason:   reason,
		Doc:      json.RawMessage(cloneBytes(c.doc)),
	}
}

func (c *Channel) syncFrameLocked() models.Frame {
	return models.Frame{
		V:        types.ProtocolVersion,
		Kind:     types.KindSync,
		Channel:  string(c.name),
		StreamID: c.streamID,
		Rev:      c.rev,
	}
}

func (c *Channel) patchFrameLocked(base uint64, patch []byte) models.Frame {
	return models.Frame{
		V:        types.ProtocolVersion,
		Kind:     types.KindPatch,
		Channel:  string(c.name),
		StreamID: c.streamID,
		Rev:      c.rev,
		Base:     base,
		Patch:    json.RawMessage(cloneBytes(patch)),
	}
}

func (c *Channel) resolveLocked(cursor *models.Cursor) []models.Frame {
	if c.rev == 0 || c.doc == nil {
		return nil
	}
	if cursor == nil {
		return []models.Frame{c.snapshotFrameLocked(types.ReasonInitial)}
	}
	if cursor.StreamID != c.streamID {
		return []models.Frame{c.snapshotFrameLocked(types.ReasonEpoch)}
	}
	if cursor.Rev > c.rev {
		return []models.Frame{c.snapshotFrameLocked(types.ReasonAhead)}
	}
	if cursor.Rev == c.rev {
		return []models.Frame{c.syncFrameLocked()}
	}
	if cursor.Rev < c.snapshotRev {
		return []models.Frame{c.snapshotFrameLocked(types.ReasonStale)}
	}
	need := cursor.Rev + 1
	idx := -1
	for i := range c.history {
		if c.history[i].frame.Rev == need {
			idx = i
			break
		}
	}
	if idx < 0 {
		return []models.Frame{c.snapshotFrameLocked(types.ReasonStale)}
	}
	frames := make([]models.Frame, 0, len(c.history)-idx)
	for i := idx; i < len(c.history); i++ {
		e := c.history[i]
		if e.frame.Rev != need || e.frame.Kind != types.KindPatch || e.frame.Base != need-1 {
			return []models.Frame{c.snapshotFrameLocked(types.ReasonStale)}
		}
		frames = append(frames, cloneFrame(e.frame))
		need++
		if e.frame.Rev == c.rev {
			break
		}
	}
	if need != c.rev+1 {
		return []models.Frame{c.snapshotFrameLocked(types.ReasonStale)}
	}
	return frames
}

func (c *Channel) attach(sub *Subscriber, cursor *models.Cursor) ([]models.Frame, func()) {
	c.mu.Lock()
	c.trimLocked(c.hub.opts.Now())
	frames := c.resolveLocked(cursor)
	sub.registerChannel(c.name)
	wasEmpty := len(c.subs) == 0
	c.subs[sub] = struct{}{}
	onFirst := c.onFirst
	c.mu.Unlock()
	if wasEmpty && onFirst != nil {
		return frames, onFirst
	}
	return frames, nil
}

func (c *Channel) detach(sub *Subscriber) func() {
	c.mu.Lock()
	delete(c.subs, sub)
	empty := len(c.subs) == 0
	onLast := c.onLast
	c.mu.Unlock()
	if empty && onLast != nil {
		return onLast
	}
	return nil
}

func (c *Channel) fanoutLocked(current models.Frame) ([]*Subscriber, models.Frame) {
	if len(c.subs) == 0 {
		return nil, models.Frame{}
	}
	subs := make([]*Subscriber, 0, len(c.subs))
	for s := range c.subs {
		subs = append(subs, s)
	}
	overflow := c.snapshotFrameLocked(types.ReasonOverflow)
	return subs, overflow
}

func (c *Channel) fanout(subs []*Subscriber, frame, overflow models.Frame) {
	for _, s := range subs {
		s.offer(c.name, cloneFrame(frame), overflow, c.hub.opts.MaxPendingFrames, c.hub.opts.MaxPendingBytes)
	}
}

func (c *Channel) subscriberCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.subs)
}

func (c *Channel) lastFrame() (models.Frame, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.rev == 0 || c.doc == nil {
		return models.Frame{}, false
	}
	return c.snapshotFrameLocked(types.ReasonInitial), true
}

func cloneBytes(b []byte) []byte {
	if b == nil {
		return nil
	}
	return append([]byte(nil), b...)
}

func cloneFrame(f models.Frame) models.Frame {
	f.Doc = json.RawMessage(cloneBytes(f.Doc))
	f.Patch = json.RawMessage(cloneBytes(f.Patch))
	return f
}

func frameSize(f models.Frame) int {
	return len(f.Doc) + len(f.Patch) + 64
}
