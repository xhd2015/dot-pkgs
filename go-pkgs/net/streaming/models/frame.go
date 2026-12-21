// Package models holds the data structures and DTOs exchanged by the
// streaming framework.
package models

import (
	"encoding/json"

	"github.com/xhd2015/dot-pkgs/go-pkgs/net/streaming/types"
)

// Cursor is a client's consumed position on one channel.
type Cursor struct {
	StreamID types.StreamID `json:"streamId"`
	Rev      uint64         `json:"rev"`
}

// Subscription describes one channel a subscriber wants to read. Name is the
// client-facing channel/event name (and cursor key); Channel is the physical
// hub channel, which may be scoped by the consumer.
type Subscription struct {
	Name    string
	Channel types.ChannelName
	Cursor  *Cursor
}

// Frame is the JSON envelope written as one SSE data frame. Doc is present on
// snapshots, Patch on patches, and neither on sync.
type Frame struct {
	V        int             `json:"v"`
	Kind     types.Kind      `json:"kind"`
	Channel  string          `json:"channel,omitempty"`
	StreamID types.StreamID  `json:"streamId,omitempty"`
	Rev      uint64          `json:"rev"`
	Base     uint64          `json:"base,omitempty"`
	Reason   types.Reason    `json:"reason,omitempty"`
	Doc      json.RawMessage `json:"doc,omitempty"`
	Patch    json.RawMessage `json:"patch,omitempty"`
}

// Plan is the initial delivery prepared for one subscription: a snapshot,
// a sync, or a contiguous sequence of backfill patches.
type Plan struct {
	Subscription Subscription
	Frames       []Frame
}
