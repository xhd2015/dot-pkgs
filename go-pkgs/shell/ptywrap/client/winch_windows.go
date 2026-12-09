//go:build windows

package client

import "os"

// winchSignals is empty on Windows: a console resize is not delivered as a
// signal, and this client has no console input loop to read it from. The
// initial size is still sent.
func winchSignals() []os.Signal { return nil }
