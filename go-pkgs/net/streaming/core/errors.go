package core

import "errors"

var (
	ErrNoChannels     = errors.New("no update channel named")
	ErrUnknownChannel = errors.New("unknown update channel")
)
