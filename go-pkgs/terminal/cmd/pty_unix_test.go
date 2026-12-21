//go:build !windows

package cmd

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestRunPtyExecutesCommand(t *testing.T) {
	var out bytes.Buffer
	shell := shellPolicy("/bin/bash")
	spec := RunSpec{
		Argv:   []string{shell, "-l", "-c", ptyRunScript, "cmdtest", t.TempDir(), "printf hello"},
		Line:   "printf hello",
		Dir:    t.TempDir(),
		Env:    ptyEnv(nil),
		Rows:   24,
		Cols:   80,
		Stdout: &out,
	}
	if err := runPty(context.Background(), spec); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "hello") {
		t.Fatalf("output = %q", out.String())
	}
}
