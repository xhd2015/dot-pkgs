package core

import (
	"crypto/rand"
	"encoding/hex"
	"time"

	"github.com/xhd2015/dot-pkgs/go-pkgs/net/streaming/types"
)

// Options configures a Hub and its channels.
type Options struct {
	// Lookback is how long published patches remain available for cursor
	// replay. Default 5 minutes.
	Lookback time.Duration
	// MaxLookbackBytes bounds the retained patch history per channel.
	// Zero uses the default; a negative value disables the byte bound.
	MaxLookbackBytes int
	// MaxPendingFrames / MaxPendingBytes bound a subscriber's live queue. When
	// exceeded the queued patches are replaced by a current snapshot.
	MaxPendingFrames int
	MaxPendingBytes  int
	// Now and NewStreamID are test seams; zero values use the real clock and a
	// random stream id.
	Now         func() time.Time
	NewStreamID func() types.StreamID
}

const (
	DefaultLookback         = 5 * time.Minute
	DefaultMaxLookbackBytes = 16 << 20
	DefaultMaxPendingFrames = 256
	DefaultMaxPendingBytes  = 16 << 20
)

func (o Options) defaults() Options {
	if o.Lookback == 0 {
		o.Lookback = DefaultLookback
	}
	if o.MaxLookbackBytes == 0 {
		o.MaxLookbackBytes = DefaultMaxLookbackBytes
	}
	if o.MaxPendingFrames == 0 {
		o.MaxPendingFrames = DefaultMaxPendingFrames
	}
	if o.MaxPendingBytes == 0 {
		o.MaxPendingBytes = DefaultMaxPendingBytes
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.NewStreamID == nil {
		o.NewStreamID = newStreamID
	}
	return o
}

func newStreamID() types.StreamID {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return types.StreamID(hex.EncodeToString([]byte(time.Now().String())))
	}
	return types.StreamID(hex.EncodeToString(b[:]))
}
