// Package types holds the wire vocabulary of the streaming framework:
// channel names, stream epochs, revisions, frame kinds, and snapshot reasons.
package types

// ProtocolVersion is the envelope version carried by every frame.
const ProtocolVersion = 1

// ChannelName identifies a state document channel inside a Hub.
type ChannelName string

// StreamID identifies one incarnation of a channel. It changes when the
// server process restarts or a channel is recreated, so a client holding an
// old cursor knows it must accept a fresh snapshot.
type StreamID string

// Kind is the kind of one streamed frame.
type Kind string

const (
	KindSnapshot Kind = "snapshot"
	KindPatch    Kind = "patch"
	KindSync     Kind = "sync"
)

// Reason explains why a snapshot was sent instead of a patch.
type Reason string

const (
	ReasonInitial  Reason = "initial"
	ReasonAhead    Reason = "ahead"
	ReasonEpoch    Reason = "epoch"
	ReasonStale    Reason = "stale"
	ReasonOverflow Reason = "overflow"
	ReasonReset    Reason = "reset"
	ReasonFallback Reason = "fallback"
)
