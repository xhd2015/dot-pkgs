package cmd

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/xhd2015/dot-pkgs/go-pkgs/terminal/cmd/models"
	cmdtypes "github.com/xhd2015/dot-pkgs/go-pkgs/terminal/cmd/types"
)

// hostEngine builds an engine whose runs go to a host that runs in this
// process: the pty run comes from the test's own answer, so nothing about the
// machine is involved.
func hostEngine(t *testing.T, run RunFunc, dataDir, workspace string) *Engine {
	t.Helper()
	return New(Options{
		DataDir: func() (string, error) { return dataDir, nil },
		Resolve: func(_ context.Context, target models.Target) (models.Scope, error) {
			if target.SessionID == 1 {
				return models.Scope{
					Key:        SessionKey("dsh", "s1"),
					SessionKey: "dsh\x00s1",
					Target:     target,
				}, nil
			}
			return models.Scope{}, errors.New("no such session")
		},
		Workspace: func(context.Context, models.Scope) (string, error) { return workspace, nil },
		Run:       run,
		SpawnHost: func(dir string) error {
			go func() {
				_ = RunHostInProcess(dir, func(ctx context.Context, spec RunSpec) error { return run(ctx, spec) })
			}()
			return nil
		},
		Alive: func(int) bool { return true },
	})
}

// waitStatus reads the run until it answers the wanted status.
func waitStatus(t *testing.T, e *Engine, runID string, want cmdtypes.RunStatus) models.RunChunk {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		chunk, err := e.Read(context.Background(), models.Target{SessionID: 1}, runID, 0)
		if err != nil {
			t.Fatal(err)
		}
		if chunk.Status == want {
			return chunk
		}
		if time.Now().After(deadline) {
			t.Fatalf("run stayed %s, wanted %s", chunk.Status, want)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// TestDetachedRunOutlivesTheEngineAndIsAdopted covers the whole point of the
// lifetime: the engine that started the run goes away, the run keeps going,
// and the next engine picks it up from the run directory.
func TestDetachedRunOutlivesTheEngineAndIsAdopted(t *testing.T) {
	release := make(chan struct{})
	run := func(ctx context.Context, spec RunSpec) error {
		if spec.OnStart != nil {
			spec.OnStart(77)
		}
		_, _ = io.WriteString(spec.Stdout, "started\n")
		select {
		case <-release:
		case <-ctx.Done():
			return nil
		}
		_, err := io.WriteString(spec.Stdout, "done\n")
		return err
	}
	dataDir := t.TempDir()
	workspace := t.TempDir()
	first := hostEngine(t, run, dataDir, workspace)

	meta, err := first.StartWithLifetime(context.Background(), models.Target{SessionID: 1}, "long", "", "cmd:1", LifetimeDetached)
	if err != nil {
		t.Fatal(err)
	}
	if meta.Lifetime != LifetimeDetached {
		t.Fatalf("lifetime = %q", meta.Lifetime)
	}
	waitStatus(t, first, meta.RunID, cmdtypes.RunStatusRunning)

	// The server exits: an attached run would be stopped here, a detached one
	// keeps running.
	first.Shutdown(context.Background())
	after, err := first.Read(context.Background(), models.Target{SessionID: 1}, meta.RunID, 0)
	if err != nil {
		t.Fatal(err)
	}
	if after.Status != cmdtypes.RunStatusRunning {
		t.Fatalf("status after shutdown = %s", after.Status)
	}

	// The next server meets the same run directory and adopts the host.
	second := hostEngine(t, run, dataDir, workspace)
	adopted := waitStatus(t, second, meta.RunID, cmdtypes.RunStatusRunning)
	if !adopted.Adopted {
		t.Fatalf("adopted = false, meta = %+v", adopted.RunMeta)
	}
	// The pid a card names is the child's, learned from the host that holds it —
	// in the run's own meta and in the row a listing answers.
	if adopted.PID != 77 {
		t.Fatalf("adopted pid = %d, want 77", adopted.PID)
	}
	catalog, err := second.Commands(context.Background(), models.Target{SessionID: 1}, "", "cmd:1")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, item := range catalog.Recent {
		if item.RunID != meta.RunID {
			continue
		}
		found = true
		if item.PID != 77 || !item.Adopted || item.Lifetime != LifetimeDetached {
			t.Fatalf("catalog row = %+v", item)
		}
	}
	if !found {
		t.Fatalf("adopted run is not in the recent rows: %+v", catalog.Recent)
	}
	stopped, err := second.Stop(context.Background(), models.Target{SessionID: 1}, meta.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if stopped.Status == cmdtypes.RunStatusRunning {
		t.Fatalf("stop left the run running")
	}
	close(release)
}

// TestAttachedRunDiesWithTheEngine is the other half: an attached run is the
// engine's, and its shutdown is what ends it.
func TestAttachedRunDiesWithTheEngine(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	run := func(ctx context.Context, spec RunSpec) error {
		if spec.OnStart != nil {
			spec.OnStart(11)
		}
		select {
		case <-release:
		case <-ctx.Done():
		}
		return nil
	}
	e := hostEngine(t, run, t.TempDir(), t.TempDir())
	meta, err := e.Start(context.Background(), models.Target{SessionID: 1}, "long", "", "cmd:1")
	if err != nil {
		t.Fatal(err)
	}
	if meta.Lifetime != LifetimeAttached {
		t.Fatalf("lifetime = %q", meta.Lifetime)
	}
	e.Shutdown(context.Background())
	chunk, err := e.Read(context.Background(), models.Target{SessionID: 1}, meta.RunID, 0)
	if err != nil {
		t.Fatal(err)
	}
	if chunk.Status == cmdtypes.RunStatusRunning {
		t.Fatalf("attached run survived shutdown")
	}
}

// TestLifetimeFlipsBothWaysWhileTheRunIsLive: a running command can be handed
// over to its host at any point — the pty never belonged to this process.
func TestLifetimeFlipsBothWaysWhileTheRunIsLive(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	run := func(ctx context.Context, spec RunSpec) error {
		select {
		case <-release:
		case <-ctx.Done():
		}
		return nil
	}
	dataDir, workspace := t.TempDir(), t.TempDir()
	e := hostEngine(t, run, dataDir, workspace)

	attached, err := e.Start(context.Background(), models.Target{SessionID: 1}, "long", "", "cmd:1")
	if err != nil {
		t.Fatal(err)
	}
	detached, err := e.SetLifetime(context.Background(), models.Target{SessionID: 1}, attached.RunID, LifetimeDetached)
	if err != nil {
		t.Fatal(err)
	}
	if detached.Lifetime != LifetimeDetached {
		t.Fatalf("lifetime = %q", detached.Lifetime)
	}
	// Detached now: this server leaving must not stop it.
	e.Shutdown(context.Background())
	after, err := e.Read(context.Background(), models.Target{SessionID: 1}, attached.RunID, 0)
	if err != nil {
		t.Fatal(err)
	}
	if after.Status != cmdtypes.RunStatusRunning {
		t.Fatalf("detached run stopped with the server: %s", after.Status)
	}
	// Back to attached: the next shutdown does stop it.
	next := hostEngine(t, run, dataDir, workspace)
	back, err := next.SetLifetime(context.Background(), models.Target{SessionID: 1}, attached.RunID, LifetimeAttached)
	if err != nil {
		t.Fatal(err)
	}
	if back.Lifetime != LifetimeAttached {
		t.Fatalf("lifetime = %q", back.Lifetime)
	}
	next.Shutdown(context.Background())
	chunk, err := next.Read(context.Background(), models.Target{SessionID: 1}, attached.RunID, 0)
	if err != nil {
		t.Fatal(err)
	}
	if chunk.Status == cmdtypes.RunStatusRunning {
		t.Fatalf("attached run survived shutdown")
	}
}

// TestDetachedRunKeepsItsExitRecord: when the host is gone, the record it left
// in the run directory is what a later server reports instead of "abandoned".
func TestDetachedRunKeepsItsExitRecord(t *testing.T) {
	release := make(chan struct{})
	run := func(ctx context.Context, spec RunSpec) error {
		select {
		case <-release:
		case <-ctx.Done():
		}
		return nil
	}
	dataDir, workspace := t.TempDir(), t.TempDir()
	first := hostEngine(t, run, dataDir, workspace)
	meta, err := first.StartWithLifetime(context.Background(), models.Target{SessionID: 1}, "echo", "", "cmd:1", LifetimeDetached)
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, first, meta.RunID, cmdtypes.RunStatusRunning)
	close(release)
	waitStatus(t, first, meta.RunID, cmdtypes.RunStatusExited)

	second := hostEngine(t, run, dataDir, workspace)
	chunk := waitStatus(t, second, meta.RunID, cmdtypes.RunStatusExited)
	if chunk.Status != cmdtypes.RunStatusExited {
		t.Fatalf("status = %s", chunk.Status)
	}
}
