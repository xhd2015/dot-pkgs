package gitp2p

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestDryRunDoesNotCreateWorktree: a preview must not be the first sync.
// Creating the checkout to compare against it would clone the cache and add a
// worktree, then report "already identical" — a side effect dressed as a plan.
func TestDryRunDoesNotCreateWorktree(t *testing.T) {
	local, cacheRoot, target, init := initFixture(t)
	opts := initOpts(local, target, init)
	opts.DryRun = true

	res, err := Sync(context.Background(), opts)
	if err != nil {
		t.Fatalf("dry run: %v", err)
	}
	if res.Action != "init" {
		t.Fatalf("action = %q, want init", res.Action)
	}
	if res.Noop {
		t.Fatal("a missing target is not a no-op")
	}
	if res.Init == nil || res.Init.RemoteState != StatePathMissing {
		t.Fatalf("init report = %+v", res.Init)
	}
	if _, statErr := os.Stat(target); !os.IsNotExist(statErr) {
		t.Fatal("the dry run created the target")
	}
	if dirs := cacheDirs(t, cacheRoot); len(dirs) != 0 {
		t.Fatalf("the dry run touched the cache root: %v", dirs)
	}
	if init.lookups != 0 || init.inits != 0 || init.pushed != 0 {
		t.Fatalf("the initialiser ran during a dry run: lookups=%d inits=%d pushed=%d",
			init.lookups, init.inits, init.pushed)
	}
}

// TestDryRunInitPlanCarriesLocalCounts: the plan says how much would follow the
// new worktree, from the local snapshot.
func TestDryRunInitPlanCarriesLocalCounts(t *testing.T) {
	local, _, target, init := initFixture(t)
	writeFile(t, local, "new.txt", "hello\n")
	opts := initOpts(local, target, init)
	opts.DryRun = true

	res, err := Sync(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if res.Paths != res.Local.Dirty || res.Paths == 0 {
		t.Fatalf("paths = %d, local dirty = %d", res.Paths, res.Local.Dirty)
	}
	if res.Bytes <= 0 {
		t.Fatalf("bytes = %d, want the local change size", res.Bytes)
	}
}

// TestDryRunInitPlanUsesTheInitStage: the caller gets a stage that names the
// plan, so it can print "would create" while the run is in progress.
func TestDryRunInitPlanUsesTheInitStage(t *testing.T) {
	local, _, target, init := initFixture(t)
	opts := initOpts(local, target, init)
	opts.DryRun = true
	var stages []string
	opts.OnStage = func(name string, _ SyncResult) { stages = append(stages, name) }

	if _, err := Sync(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	if len(stages) == 0 || stages[0] != "init-plan" {
		t.Fatalf("stages = %v, want init-plan first", stages)
	}
}

// TestMissingParents: only the levels that do not exist are reported.
func TestMissingParents(t *testing.T) {
	root := t.TempDir()
	existing := filepath.Join(root, "a", "b")
	if err := os.MkdirAll(existing, 0o755); err != nil {
		t.Fatal(err)
	}
	got := missingParents(filepath.Join(existing, "c", "d"))
	if len(got) != 2 {
		t.Fatalf("missing = %v, want two levels", got)
	}
	if filepath.Base(got[0]) != "d" || filepath.Base(got[1]) != "c" {
		t.Fatalf("missing = %v, want d then c (deepest first)", got)
	}
	if none := missingParents(existing); len(none) != 0 {
		t.Fatalf("an existing directory reported %v", none)
	}
}

// TestMkdirAllOwnedKeepsExistingOwners: it creates what is missing and never
// touches a level that was already there.
func TestMkdirAllOwnedKeepsExistingOwners(t *testing.T) {
	root := t.TempDir()
	existing := filepath.Join(root, "home", "u")
	if err := os.MkdirAll(existing, 0o755); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(existing)
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(existing, "seatalk", "demo")
	if err := mkdirAllOwned(target, ""); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(target); err != nil || !fi.IsDir() {
		t.Fatalf("target was not created: %v %v", fi, err)
	}
	after, err := os.Stat(existing)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(before, after) {
		t.Fatal("an existing directory was replaced")
	}
	if fi, err := os.Stat(filepath.Join(existing, "seatalk")); err != nil || !fi.IsDir() {
		t.Fatalf("the created parent is missing: %v", err)
	}
}

// TestInitCreatesParentsAsDirectories regression: a multi-level target still
// comes out complete.
func TestInitCreatesParentsAsDirectories(t *testing.T) {
	local, _, _, init := initFixture(t)
	target := filepath.Join(t.TempDir(), "a", "b", "c", "demo")
	if _, err := Sync(context.Background(), initOpts(local, target, init)); err != nil {
		t.Fatalf("init: %v", err)
	}
	for _, dir := range []string{filepath.Dir(target), filepath.Join(filepath.Dir(filepath.Dir(target)))} {
		if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
			t.Fatalf("%s missing after init: %v", dir, err)
		}
	}
	if !isCheckout(target) {
		t.Fatal("target is not a checkout")
	}
}

// TestInitFailureNamesTheUser: the parent chown is best effort, so an unknown
// user in the request cannot fail the sync.
func TestMkdirAllOwnedUnknownUser(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "x", "y")
	if err := mkdirAllOwned(dir, "no-such-user-here"); err != nil {
		t.Fatalf("unknown user must not fail the walk: %v", err)
	}
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		t.Fatalf("dir = %v err = %v", fi, err)
	}
	if strings.TrimSpace(dir) == "" {
		t.Fatal("unreachable")
	}
}
