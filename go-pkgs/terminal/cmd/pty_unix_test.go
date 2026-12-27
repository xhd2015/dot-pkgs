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
	if err := RunPty(context.Background(), spec); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "hello") {
		t.Fatalf("output = %q", out.String())
	}
}

func TestPtyCRLFKeepsBareCR(t *testing.T) {
	var out bytes.Buffer
	w := &ptyCRLF{sink: &out}
	if _, err := w.Write([]byte("hello\r\n")); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); got != "hello\n" {
		t.Fatalf("ONLCR: %q", got)
	}
	out.Reset()
	if _, err := w.Write([]byte("-\r\\\r|")); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); got != "-\r\\\r|" {
		t.Fatalf("bare CR must stay: %q", got)
	}
}
