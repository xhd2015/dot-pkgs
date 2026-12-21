//go:build windows

package cmd

import (
	"context"
	"errors"
)

// errTerminalUnsupported is the answer every terminal entry point gives on
// Windows in this build: the Cmd tab runs a Unix pseudo-terminal, and there is
// no Windows implementation yet.
var errTerminalUnsupported = errors.New("the terminal is not available in this Windows build")

func runPty(ctx context.Context, spec RunSpec) error {
	return errTerminalUnsupported
}
