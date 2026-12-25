package bring_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/xhd2015/dot-pkgs/go-pkgs/gotool/bring"
)

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCandidatesOrdersDepsFirst(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(root, "app")
	lib := filepath.Join(root, "lib")
	nested := filepath.Join(root, "nested")
	other := filepath.Join(root, "other")
	zzz := filepath.Join(root, "zzz")
	writeFile(t, filepath.Join(target, "go.mod"), `module example.com/app

go 1.21

require (
	example.com/lib v0.0.0
	example.com/nested v0.0.0 // indirect
)
`)
	writeFile(t, filepath.Join(lib, "go.mod"), "module example.com/lib\n\ngo 1.21\n")
	writeFile(t, filepath.Join(nested, "sub", "go.mod"), "module example.com/nested\n\ngo 1.21\n")
	writeFile(t, filepath.Join(other, "go.mod"), "module example.com/other\n\ngo 1.21\n")
	writeFile(t, filepath.Join(zzz, "go.mod"), "module example.com/zzz\n\ngo 1.21\n")

	registered := []bring.Project{
		{Name: "zzz", Path: zzz},
		{Name: "app", Path: target},
		{Name: "other", Path: other},
		{Name: "nested", Path: nested},
		{Name: "lib", Path: lib},
		{Name: "missing", Path: filepath.Join(root, "does-not-exist")},
	}
	got, err := bring.Candidates(target, registered)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, c := range got {
		names = append(names, c.Name)
	}
	want := "lib,nested,other,zzz"
	if strings.Join(names, ",") != want {
		t.Fatalf("order = %v, want %s", names, want)
	}
	if !got[0].Dep || got[0].Module != "example.com/lib" {
		t.Fatalf("lib candidate = %+v", got[0])
	}
	if !got[1].Dep || got[1].Module != "example.com/nested" {
		t.Fatalf("nested candidate = %+v", got[1])
	}
	if got[2].Dep || got[3].Dep {
		t.Fatalf("non-deps flagged: %+v %+v", got[2], got[3])
	}
	for _, c := range got {
		if c.Name == "app" {
			t.Fatalf("target project must not be listed: %+v", c)
		}
	}
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@example.com", "GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@example.com")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v in %s: %v\n%s", args, dir, err, out)
	}
	return strings.TrimSpace(string(out))
}

func initRepo(t *testing.T, dir, goMod string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "go.mod"), goMod)
	git(t, dir, "init", "-q")
	git(t, dir, "add", "go.mod")
	git(t, dir, "commit", "-q", "-m", "init")
}

func TestApplyMaterializesReusesAndReplaces(t *testing.T) {
	t.Setenv("WRK_DATE", "2026-01-02")
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	consumer := filepath.Join(root, "consumer")
	dep := filepath.Join(root, "lib")
	initRepo(t, consumer, "module example.com/app\n\ngo 1.21\n\nrequire example.com/lib v0.0.0\n")
	initRepo(t, dep, "module example.com/lib\n\ngo 1.21\n")

	var warns []string
	res, err := bring.Apply(consumer, []bring.Project{{Name: "lib", Path: dep}}, bring.Options{
		SkipTidy: true,
		Warn:     func(s string) { warns = append(warns, s) },
	})
	if err != nil {
		t.Fatalf("Apply: %v (warns: %v)", err, warns)
	}
	if len(res) != 1 {
		t.Fatalf("results = %d", len(res))
	}
	got := res[0]
	wantExt := filepath.Join(consumer, "external", "lib")
	if got.ExternalPath != wantExt {
		t.Fatalf("ExternalPath = %s, want %s", got.ExternalPath, wantExt)
	}
	if got.ExternalRel != "./external/lib" {
		t.Fatalf("ExternalRel = %q", got.ExternalRel)
	}
	if got.OriginPath != dep {
		t.Fatalf("OriginPath = %q, want %q", got.OriginPath, dep)
	}
	if !got.Replaced {
		t.Fatalf("Replaced = false")
	}
	if st, err := os.Stat(filepath.Join(wantExt, "go.mod")); err != nil || st.IsDir() {
		t.Fatalf("external worktree not materialized: %v", err)
	}
	gitignore, err := os.ReadFile(filepath.Join(consumer, ".gitignore"))
	if err != nil || !strings.Contains(string(gitignore), "/external") {
		t.Fatalf(".gitignore = %q, err %v", gitignore, err)
	}
	modBefore, _ := os.ReadFile(filepath.Join(consumer, "go.mod"))
	if !strings.Contains(string(modBefore), "example.com/lib => "+wantExt) {
		t.Fatalf("go.mod replace missing:\n%s", modBefore)
	}

	// Second apply reuses the existing linked worktree and does not rewrite go.mod.
	res2, err := bring.Apply(consumer, []bring.Project{{Name: "lib", Path: dep}}, bring.Options{SkipTidy: true})
	if err != nil {
		t.Fatalf("Apply #2: %v", err)
	}
	if res2[0].ExternalPath != wantExt {
		t.Fatalf("reused ExternalPath = %s, want %s", res2[0].ExternalPath, wantExt)
	}
	modAfter, _ := os.ReadFile(filepath.Join(consumer, "go.mod"))
	if string(modBefore) != string(modAfter) {
		t.Fatalf("go.mod rewritten on reuse:\nbefore:\n%s\nafter:\n%s", modBefore, modAfter)
	}
	if !strings.Contains(string(gitignore), "/external") {
		t.Fatal(".gitignore lost /external")
	}
}

func TestApplyNoDepSkipsReplace(t *testing.T) {
	t.Setenv("WRK_DATE", "2026-01-02")
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	consumer := filepath.Join(root, "consumer")
	dep := filepath.Join(root, "lib")
	initRepo(t, consumer, "module example.com/app\n\ngo 1.21\n\nrequire example.com/lib v0.0.0\n")
	initRepo(t, dep, "module example.com/lib\n\ngo 1.21\n")
	modBefore, _ := os.ReadFile(filepath.Join(consumer, "go.mod"))
	if _, err := bring.Apply(consumer, []bring.Project{{Name: "lib", Path: dep}}, bring.Options{NoDep: true, SkipTidy: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(consumer, "external", "lib", "go.mod")); err != nil {
		t.Fatalf("external worktree missing: %v", err)
	}
	modAfter, _ := os.ReadFile(filepath.Join(consumer, "go.mod"))
	if string(modBefore) != string(modAfter) {
		t.Fatal("NoDep changed go.mod")
	}
}

func TestEnsureExternalCreatesAndReuses(t *testing.T) {
	t.Setenv("WRK_DATE", "2026-01-02")
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	consumer := filepath.Join(root, "consumer")
	dep := filepath.Join(root, "lib")
	initRepo(t, consumer, "module example.com/app\n\ngo 1.21\n")
	initRepo(t, dep, "module example.com/lib\n\ngo 1.21\n")

	first, err := bring.EnsureExternal(consumer, dep)
	if err != nil {
		t.Fatalf("first EnsureExternal: %v", err)
	}
	if first.Reused {
		t.Fatalf("first plan unexpectedly reused: %+v", first)
	}
	if first.ExternalPath != filepath.Join(consumer, "external", "lib") {
		t.Fatalf("first path = %q", first.ExternalPath)
	}
	if _, err := os.Stat(filepath.Join(first.ExternalPath, "go.mod")); err != nil {
		t.Fatalf("external worktree missing: %v", err)
	}

	second, err := bring.EnsureExternal(consumer, dep)
	if err != nil {
		t.Fatalf("second EnsureExternal: %v", err)
	}
	if !second.Reused || second.ExternalPath != first.ExternalPath {
		t.Fatalf("second plan = %+v, want reuse of %s", second, first.ExternalPath)
	}
}

func TestEnsureExternalSkipsUnregisteredPathAndPreservesIt(t *testing.T) {
	t.Setenv("WRK_DATE", "2026-01-02")
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	consumer := filepath.Join(root, "consumer")
	dep := filepath.Join(root, "lib")
	initRepo(t, consumer, "module example.com/app\n\ngo 1.21\n")
	initRepo(t, dep, "module example.com/lib\n\ngo 1.21\n")
	occupied := filepath.Join(consumer, "external", "lib")
	marker := filepath.Join(occupied, "sentinel.txt")
	writeFile(t, marker, "keep")

	plan, err := bring.EnsureExternal(consumer, dep)
	if err != nil {
		t.Fatalf("EnsureExternal: %v", err)
	}
	if plan.ExternalPath != filepath.Join(consumer, "external", "lib-1") {
		t.Fatalf("ExternalPath = %q, want skipped suffix", plan.ExternalPath)
	}
	if data, err := os.ReadFile(marker); err != nil || string(data) != "keep" {
		t.Fatalf("occupied dir changed: %q, err=%v", data, err)
	}
	if _, err := os.Stat(filepath.Join(plan.ExternalPath, "go.mod")); err != nil {
		t.Fatalf("new external worktree missing: %v", err)
	}
}

func TestEnsureExternalDoesNotHijackExistingAutoBranch(t *testing.T) {
	t.Setenv("WRK_DATE", "2026-01-02")
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	consumer := filepath.Join(root, "consumer")
	dep := filepath.Join(root, "lib")
	initRepo(t, consumer, "module example.com/app\n\ngo 1.21\n")
	initRepo(t, dep, "module example.com/lib\n\ngo 1.21\n")
	depBranch := git(t, dep, "branch", "--show-current")
	preferred := depBranch + "-2026-01-02"
	git(t, dep, "branch", preferred)
	before := git(t, dep, "rev-parse", "refs/heads/"+preferred)

	plan, err := bring.EnsureExternal(consumer, dep)
	if err != nil {
		t.Fatalf("EnsureExternal: %v", err)
	}
	if plan.Branch != preferred+"-1" {
		t.Fatalf("Branch = %q, want %q", plan.Branch, preferred+"-1")
	}
	if after := git(t, dep, "rev-parse", "refs/heads/"+preferred); after != before {
		t.Fatalf("existing branch moved: %s -> %s", before, after)
	}
	if active := git(t, plan.ExternalPath, "branch", "--show-current"); active != preferred+"-1" {
		t.Fatalf("worktree branch = %q, want %q", active, preferred+"-1")
	}
}

func TestEnsureExternalConcurrentCallersConverge(t *testing.T) {
	t.Setenv("WRK_DATE", "2026-01-02")
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	consumer := filepath.Join(root, "consumer")
	dep := filepath.Join(root, "lib")
	initRepo(t, consumer, "module example.com/app\n\ngo 1.21\n")
	initRepo(t, dep, "module example.com/lib\n\ngo 1.21\n")
	writeFile(t, filepath.Join(consumer, ".gitignore"), "/external\n")

	const callers = 4
	plans := make([]bring.ExternalPlan, callers)
	errs := make([]error, callers)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < callers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			plans[i], errs[i] = bring.EnsureExternal(consumer, dep)
		}(i)
	}
	close(start)
	wg.Wait()
	for i := 0; i < callers; i++ {
		if errs[i] != nil {
			t.Fatalf("caller %d: %v", i, errs[i])
		}
		if plans[i].ExternalPath != plans[0].ExternalPath {
			t.Fatalf("caller %d path = %q, caller 0 path = %q", i, plans[i].ExternalPath, plans[0].ExternalPath)
		}
	}
	entries, err := os.ReadDir(filepath.Join(consumer, "external"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "lib" {
		t.Fatalf("external entries = %v, want one lib worktree", entries)
	}
}
