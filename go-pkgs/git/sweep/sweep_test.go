package sweep

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The classifier is the single answer to two questions that used to disagree: is
// the tree too dirty to update, and what may an automatic commit stage. These
// tests pin the cases where the two would drift apart.

func gitRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"init", "--quiet"},
		{"config", "user.email", "t@example.com"},
		{"config", "user.name", "t"},
		{"config", "core.hooksPath", os.DevNull},
	} {
		run(t, resolved, args...)
	}
	write(t, filepath.Join(resolved, "README.md"), "# kb\n")
	run(t, resolved, "add", "-A")
	run(t, resolved, "commit", "-qm", "init")
	return resolved
}

func run(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func write(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeBinary(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	// A PNG header is enough for content sniffing; the tail is arbitrary bytes.
	body := append([]byte("\x89PNG\r\n\x1a\n"), []byte{0, 0, 0, 13, 0xff, 0xfe, 0x00, 0x01}...)
	if err := os.WriteFile(path, body, 0o644); err != nil {
		t.Fatal(err)
	}
}

// writeOpaqueBinary writes content with no recognized magic: only the NUL byte
// marks it as binary, which is how a .pyc reads to the sniffer.
func writeOpaqueBinary(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	body := []byte{0x00, 0x0d, 0x0a, 0x00, 0xfe, 0x01, 0x02, 0x00}
	if err := os.WriteFile(path, body, 0o644); err != nil {
		t.Fatal(err)
	}
}

func build(t *testing.T, dir string, prefixes ...string) *Plan {
	t.Helper()
	plan, err := BuildPlan(context.Background(), Options{Dir: dir, ExcludePrefixes: prefixes})
	if err != nil {
		t.Fatal(err)
	}
	return plan
}

func included(plan *Plan) []string { return plan.IncludePaths() }

func excludedReason(plan *Plan, path string) (string, bool) {
	for _, e := range plan.Exclude {
		if e.Path == path {
			return e.Reason, true
		}
	}
	return "", false
}

// A clean tree must be clean under this predicate, so a fetch/ff update proceeds.
func TestCleanTreeHasNothingToInclude(t *testing.T) {
	dir := gitRepo(t)
	plan := build(t, dir)
	if plan.Dirty() {
		t.Fatalf("clean tree reported dirty: %+v", plan.Include)
	}
	if got := plan.ExcludedCounts(); got != "" {
		t.Fatalf("clean tree reported exclusions: %q", got)
	}
}

// The bug this package exists for: a binary file that no automatic commit may
// stage must also not make the tree "dirty" for update purposes, or the update is
// skipped forever.
func TestBinaryOnlyTreeIsNotDirty(t *testing.T) {
	dir := gitRepo(t)
	writeBinary(t, filepath.Join(dir, "assets", "logo.png"))
	plan := build(t, dir)
	if plan.Dirty() {
		t.Fatalf("binary-only dirt must not block updates: %+v", plan.Include)
	}
	if len(plan.Exclude) != 1 || !plan.Exclude[0].Binary {
		t.Fatalf("binary must be excluded and marked: %+v", plan.Exclude)
	}
	if got := plan.ExcludedCounts(); got != "1 binary file" {
		t.Fatalf("ExcludedCounts = %q", got)
	}
}

// git collapses a new directory into one "dir/" entry unless asked for -uall. A
// directory has no content to sniff, so the __pycache__ case would otherwise be
// staged as if it were knowledge.
func TestUntrackedDirectoryIsInspectedPerFile(t *testing.T) {
	dir := gitRepo(t)
	writeOpaqueBinary(t, filepath.Join(dir, "scripts", "__pycache__", "publish.cpython-314.pyc"))
	write(t, filepath.Join(dir, "scripts", "publish.py"), "print('hi')\n")
	plan := build(t, dir)
	got := included(plan)
	if len(got) != 1 || got[0] != "scripts/publish.py" {
		t.Fatalf("include = %v, want only the text file", got)
	}
	if reason, ok := excludedReason(plan, "scripts/__pycache__/publish.cpython-314.pyc"); !ok {
		t.Fatalf("pyc must be excluded per file, got %+v", plan.Exclude)
	} else if !strings.Contains(reason, "binary") {
		t.Fatalf("pyc exclusion reason = %q", reason)
	}
}

// Scratch policy belongs to the caller; the prefix must be honoured on both ends
// of a rename so a move out of an ignored directory is still visible.
func TestExcludePrefixesHonouredOnBothEndsOfRename(t *testing.T) {
	dir := gitRepo(t)
	write(t, filepath.Join(dir, "state", "keep.json"), "{}\n")
	run(t, dir, "add", "-A")
	run(t, dir, "commit", "-qm", "state")

	write(t, filepath.Join(dir, "state", "keep.json"), "{\"v\":2}\n")
	write(t, filepath.Join(dir, "notes.md"), "# note\n")
	plan := build(t, dir, "state/")
	if got := included(plan); len(got) != 1 || got[0] != "notes.md" {
		t.Fatalf("include = %v, want only notes.md", got)
	}

	// Moving a file out of the excluded directory is a real change.
	run(t, dir, "mv", "state/keep.json", "notes-state.json")
	plan = build(t, dir, "state/")
	reason, ok := excludedReason(plan, "notes-state.json")
	if !ok || !strings.Contains(reason, "rename") {
		t.Fatalf("rename out of an excluded prefix must be excluded with a rename reason, got %+v", plan.Exclude)
	}
}

func TestDeletionIsAlwaysIncluded(t *testing.T) {
	dir := gitRepo(t)
	write(t, filepath.Join(dir, "old.md"), "# old\n")
	run(t, dir, "add", "-A")
	run(t, dir, "commit", "-qm", "old")
	run(t, dir, "rm", "-q", "old.md")

	plan := build(t, dir)
	got := included(plan)
	if len(got) != 1 || got[0] != "old.md" {
		t.Fatalf("include = %v, want the deletion", got)
	}
	if plan.Include[0].Kind != KindDeleted {
		t.Fatalf("kind = %q, want deleted", plan.Include[0].Kind)
	}
}

func TestStagedAndUnstagedBothCount(t *testing.T) {
	dir := gitRepo(t)
	write(t, filepath.Join(dir, "a.md"), "a2\n")
	write(t, filepath.Join(dir, "b.md"), "b\n")
	run(t, dir, "add", "a.md")
	plan := build(t, dir)
	got := included(plan)
	if len(got) != 2 {
		t.Fatalf("include = %v, want staged + untracked", got)
	}
}

// Without a read budget every unknown path is assumed binary: the safe answer
// when the caller cannot afford content inspection.
func TestNegativeMaxFileBytesTreatsEverythingBinary(t *testing.T) {
	dir := gitRepo(t)
	write(t, filepath.Join(dir, "doc.md"), "# hi\n")
	plan, err := BuildPlan(context.Background(), Options{Dir: dir, MaxFileBytes: -1})
	if err != nil {
		t.Fatal(err)
	}
	if plan.Dirty() {
		t.Fatalf("no-inspection mode must not report dirt: %+v", plan.Include)
	}
}

// Oversized files are not read; the bound is a policy the caller can see.
func TestOversizedFileIsExcludedNotRead(t *testing.T) {
	dir := gitRepo(t)
	write(t, filepath.Join(dir, "big.md"), strings.Repeat("x", 4096))
	plan, err := BuildPlan(context.Background(), Options{Dir: dir, MaxFileBytes: 1024})
	if err != nil {
		t.Fatal(err)
	}
	if plan.Dirty() {
		t.Fatalf("oversized file must be excluded: %+v", plan.Include)
	}
	if reason, ok := excludedReason(plan, "big.md"); !ok || !strings.Contains(reason, "larger than") {
		t.Fatalf("reason = %q", reason)
	}
}

// ParsePorcelain reads the -z shape: a rename carries its source as the next
// field, and two entries never merge into one.
func TestParsePorcelainHandlesRenameAndUntracked(t *testing.T) {
	raw := "R  b.txt\x00a.txt\x00?? d/x.pyc\x00 M README.md\x00"
	entries := ParsePorcelain(raw)
	if len(entries) != 3 {
		t.Fatalf("entries = %+v, want 3", entries)
	}
	if entries[0].Path != "b.txt" || entries[0].OrigPath != "a.txt" || entries[0].Status != "R " {
		t.Fatalf("rename entry = %+v", entries[0])
	}
	if entries[1].Status != "??" || entries[1].Path != "d/x.pyc" {
		t.Fatalf("untracked entry = %+v", entries[1])
	}
	// The leading space of " M" is meaningful and must survive parsing.
	if entries[2].Status != " M" || entries[2].Path != "README.md" {
		t.Fatalf("modified entry = %+v", entries[2])
	}
}

// A nested repository is reported as "dir/". There is no content to check and
// committing the gitlink could point at a commit nobody else has.
func TestNestedRepositoryDirectoryIsExcluded(t *testing.T) {
	dir := gitRepo(t)
	inner := filepath.Join(dir, "vendor", "inner")
	if err := os.MkdirAll(inner, 0o755); err != nil {
		t.Fatal(err)
	}
	run(t, inner, "init", "--quiet")
	write(t, filepath.Join(inner, "x.md"), "# inner\n")
	plan := build(t, dir)
	if plan.Dirty() {
		t.Fatalf("gitlink must be excluded: %+v", plan.Include)
	}
	if reason, ok := excludedReason(plan, "vendor/inner"); !ok {
		t.Fatalf("nested repo not excluded: %+v", plan.Exclude)
	} else if !strings.Contains(reason, "nested repository") {
		t.Fatalf("reason = %q", reason)
	}
}

// A deletion whose removal is already staged must be reported as such. Handing it
// to `git add` fails for the whole command ("pathspec did not match any files"), so
// one staged deletion would otherwise block every automatic commit -- and every
// `git add -A` produces exactly that state.
func TestStagedDeleteIsMarked(t *testing.T) {
	dir := gitRepo(t)
	write(t, filepath.Join(dir, "docs", "old.md"), "# old\n")
	run(t, dir, "add", "-A")
	run(t, dir, "commit", "-qm", "old")
	run(t, dir, "rm", "-q", "docs/old.md")
	write(t, filepath.Join(dir, "new.md"), "# new\n")
	run(t, dir, "add", "-A")

	plan := build(t, dir)
	byPath := map[string]Path{}
	for _, p := range plan.Include {
		byPath[p.Path] = p
	}
	deleted, ok := byPath["docs/old.md"]
	if !ok {
		t.Fatalf("staged delete missing from include: %+v", plan.Include)
	}
	if !deleted.StagedDeleted() {
		t.Fatalf("staged delete not detected: %+v", deleted)
	}
	if deleted.IndexStatus != "D" {
		t.Fatalf("index status = %q, want D", deleted.IndexStatus)
	}
	// A plain modification is not a staged delete, and must not be skipped.
	write(t, filepath.Join(dir, "README.md"), "# changed\n")
	plan = build(t, dir)
	for _, p := range plan.Include {
		if p.Path == "README.md" && p.StagedDeleted() {
			t.Fatalf("modification misread as staged delete: %+v", p)
		}
	}
}

// An unstaged delete (" D") is not in the index yet, so it must be staged normally.
func TestUnstagedDeleteIsNotMarkedAsStaged(t *testing.T) {
	dir := gitRepo(t)
	write(t, filepath.Join(dir, "gone.md"), "# gone\n")
	run(t, dir, "add", "-A")
	run(t, dir, "commit", "-qm", "gone")
	if err := os.Remove(filepath.Join(dir, "gone.md")); err != nil {
		t.Fatal(err)
	}
	plan := build(t, dir)
	if len(plan.Include) != 1 {
		t.Fatalf("include = %+v", plan.Include)
	}
	if plan.Include[0].StagedDeleted() {
		t.Fatalf("unstaged delete misread as staged: %+v", plan.Include[0])
	}
}
