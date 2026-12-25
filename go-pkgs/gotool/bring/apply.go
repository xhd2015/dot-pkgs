package bring

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/xhd2015/dot-pkgs/go-pkgs/git/worktree"
	"github.com/xhd2015/dot-pkgs/go-pkgs/gotool/commands"
	"github.com/xhd2015/dot-pkgs/go-pkgs/gotool/mod/scan"
)

// Options controls Apply.
type Options struct {
	// NoDep creates/reuses the external worktrees only; it skips go.mod
	// replace and tidy.
	NoDep bool
	// TolerateReplaceErrors reports replace/tidy failures through Warn and
	// keeps going instead of failing the call (the wrk CLI's soft-skip).
	TolerateReplaceErrors bool
	// SkipTidy leaves go mod tidy out (tests, or callers that tidy later).
	SkipTidy bool
	// RunTidy overrides the tidy command (tests).
	RunTidy func(dir string) error
	// Warn receives non-fatal notices such as a soft-skipped replace.
	Warn func(string)
}

// Result is one brought project.
type Result struct {
	Name         string
	OriginPath   string
	ExternalPath string
	// ExternalRel is the ./external/<name> spelling relative to the consumer
	// checkout, as used in prompts.
	ExternalRel string
	Branch      string
	Replaced    bool
}

// ExternalPlan is the read-only plan for one external worktree (or an existing
// worktree chosen for reuse).
type ExternalPlan struct {
	ConsumerTop  string
	DepPath      string
	DepMain      string
	DepBranch    string
	DepSource    string
	ExternalPath string
	Branch       string
	Reused       bool
	ReusedPaths  []string
}

// PlanExternal resolves the external worktree location and branch for depPath
// under consumerTop without writing anything. Existing live linked worktrees
// of the dependency under {consumerTop}/external are reused first.
func PlanExternal(consumerTop, depPath string) (ExternalPlan, error) {
	top, err := normalizeDir(consumerTop)
	if err != nil {
		return ExternalPlan{}, fmt.Errorf("resolve consumer top: %w", err)
	}
	depAbs, err := normalizeDir(depPath)
	if err != nil {
		return ExternalPlan{}, fmt.Errorf("resolve dependency %s: %w", depPath, err)
	}
	depSource, err := worktree.ShowToplevel(depAbs)
	if err != nil {
		return ExternalPlan{}, err
	}
	depMain, err := worktree.ResolveMainRepo(depSource)
	if err != nil {
		return ExternalPlan{}, err
	}
	plan := ExternalPlan{ConsumerTop: top, DepPath: depAbs, DepMain: depMain, DepSource: depSource}

	existing, err := existingExternalForDep(top, depMain)
	if err != nil {
		return ExternalPlan{}, err
	}
	if len(existing) > 0 {
		plan.Reused = true
		plan.ReusedPaths = existing
		plan.ExternalPath = existing[0]
		return plan, nil
	}

	depBranch, err := worktree.ReadBranch(depAbs)
	if err != nil {
		return ExternalPlan{}, err
	}
	token := depBranch
	if depBranch == "HEAD" {
		token, err = shortHEAD(depSource)
		if err != nil {
			return ExternalPlan{}, err
		}
	} else {
		token = sanitizeBranchToken(depBranch)
	}
	date := resolveWrkDate()
	externalPath, err := pickExternalAutoPath(top, filepath.Base(depMain))
	if err != nil {
		return ExternalPlan{}, err
	}
	branch, err := pickExternalAutoBranch(depMain, token, date)
	if err != nil {
		return ExternalPlan{}, err
	}
	plan.DepBranch = depBranch
	plan.ExternalPath = externalPath
	plan.Branch = branch
	return plan, nil
}

// EnsureExternal materializes (or reuses) the dependency worktree under
// {consumerTop}/external and ensures /external is gitignored when consumerTop
// is inside a git worktree.
func EnsureExternal(consumerTop, depPath string) (ExternalPlan, error) {
	plan, err := PlanExternal(consumerTop, depPath)
	if err != nil {
		return ExternalPlan{}, err
	}
	externalDir := filepath.Join(plan.ConsumerTop, "external")
	if err := os.MkdirAll(externalDir, 0o755); err != nil {
		return ExternalPlan{}, fmt.Errorf("create external dir: %w", err)
	}
	if worktree.IsInsideWorkTree(plan.ConsumerTop) {
		if err := ensureGitignoreExternal(plan.ConsumerTop); err != nil {
			return ExternalPlan{}, err
		}
	}
	if plan.Reused {
		return plan, nil
	}
	if plan.DepBranch == "HEAD" {
		return ExternalPlan{}, fmt.Errorf("dep repository is on a detached HEAD")
	}
	if plan.Branch == "" {
		return ExternalPlan{}, fmt.Errorf("internal: planned new external path without branch: %s", plan.ExternalPath)
	}
	var output strings.Builder
	result, err := worktree.Ensure(context.Background(), worktree.EnsureOptions{
		Repo:       plan.DepMain,
		Path:       plan.ExternalPath,
		Branch:     plan.Branch,
		StartPoint: plan.DepBranch,
		Mode:       worktree.EnsureReuse,
		Output:     &output,
	})
	if err != nil {
		if out := strings.TrimSpace(output.String()); out != "" {
			return ExternalPlan{}, fmt.Errorf("git worktree add for %s: %w: %s", filepath.Base(plan.DepMain), err, out)
		}
		return ExternalPlan{}, fmt.Errorf("git worktree add for %s: %w", filepath.Base(plan.DepMain), err)
	}
	if result.Outcome == worktree.EnsureOutcomeReused {
		plan.Reused = true
		plan.ReusedPaths = []string{result.Entry.Path}
		plan.ExternalPath = result.Entry.Path
	}
	return plan, nil
}

// Apply brings projects into consumerCheckout in the given order: every project
// gets a linked worktree under {consumerTop}/external (reused if present), then
// consumer modules that require a dependency module get an absolute replace and
// one tidy. It returns one Result per project in input order.
//
// Errors are fail-fast: earlier worktrees stay on disk and a retry reuses them.
func Apply(consumerCheckout string, projects []Project, opts Options) ([]Result, error) {
	consumerAbs, err := normalizeDir(consumerCheckout)
	if err != nil {
		return nil, fmt.Errorf("resolve consumer: %w", err)
	}
	if st, err := os.Stat(consumerAbs); err != nil {
		return nil, fmt.Errorf("consumer checkout %s: %w", consumerAbs, err)
	} else if !st.IsDir() {
		return nil, fmt.Errorf("consumer checkout is not a directory: %s", consumerAbs)
	}
	inside := worktree.IsInsideWorkTree(consumerAbs)
	consumerTop := consumerAbs
	if inside {
		consumerTop, err = worktree.ShowToplevel(consumerAbs)
		if err != nil {
			return nil, err
		}
	}

	results := make([]Result, 0, len(projects))
	for _, p := range projects {
		origin, err := normalizeDir(p.Path)
		if err != nil || origin == "" {
			return results, fmt.Errorf("invalid project path: %q", p.Path)
		}
		plan, err := EnsureExternal(consumerTop, origin)
		if err != nil {
			return results, err
		}
		rel, err := externalRel(consumerTop, plan.ExternalPath)
		if err != nil {
			return results, err
		}
		name := p.Name
		if name == "" {
			name = filepath.Base(origin)
		}
		results = append(results, Result{
			Name:         name,
			OriginPath:   origin,
			ExternalPath: plan.ExternalPath,
			ExternalRel:  rel,
			Branch:       plan.Branch,
		})
	}

	if !opts.NoDep {
		if !inside {
			opts.warn(fmt.Sprintf("SKIP local dep replacement: %s is not a git repository", consumerAbs))
			return results, nil
		}
		if err := applyReplaces(consumerTop, results, opts); err != nil {
			return results, err
		}
	}
	return results, nil
}

func applyReplaces(consumerTop string, results []Result, opts Options) error {
	type depTarget struct {
		externalDir string
		resultIndex int
	}
	depModules := make(map[string]depTarget)
	for i, r := range results {
		modules, err := scan.Scan(r.OriginPath, scan.Options{})
		if err != nil {
			return fmt.Errorf("scan dep modules in %s: %w", r.OriginPath, err)
		}
		for _, m := range modules {
			if m.Path == "" {
				continue
			}
			extDir := r.ExternalPath
			if m.Dir != "" && m.Dir != "." {
				extDir = filepath.Join(r.ExternalPath, filepath.FromSlash(m.Dir))
			}
			if _, ok := depModules[m.Path]; !ok {
				depModules[m.Path] = depTarget{externalDir: extDir, resultIndex: i}
			}
		}
	}
	if len(depModules) == 0 {
		return nil
	}
	consumers, err := scan.Scan(consumerTop, scan.Options{})
	if err != nil {
		return fmt.Errorf("scan consumer modules in %s: %w", consumerTop, err)
	}
	for _, cm := range consumers {
		modDir := consumerTop
		if cm.Dir != "" && cm.Dir != "." {
			modDir = filepath.Join(consumerTop, filepath.FromSlash(cm.Dir))
		}
		wanted := make(map[string]struct{}, len(cm.Requires)+len(cm.Replaces))
		for _, req := range cm.Requires {
			if req.Path != "" {
				wanted[req.Path] = struct{}{}
			}
		}
		for _, repl := range cm.Replaces {
			if repl.OldPath != "" {
				wanted[repl.OldPath] = struct{}{}
			}
		}
		var matched []string
		for depPath := range depModules {
			if _, ok := wanted[depPath]; ok {
				matched = append(matched, depPath)
			}
		}
		if len(matched) == 0 {
			continue
		}
		sort.Strings(matched)
		changed := false
		for _, depPath := range matched {
			target := depModules[depPath]
			if replaceEquivalent(cm, modDir, depPath, target.externalDir) {
				continue
			}
			if err := commands.GoModEditReplace(depPath, target.externalDir, &commands.GoModEditOptions{
				Dir:    modDir,
				Stderr: false,
				Stdout: false,
			}); err != nil {
				msg := fmt.Sprintf("replace %s in %s: %v", depPath, modDir, err)
				if opts.TolerateReplaceErrors {
					opts.warn(msg)
					continue
				}
				return errors.New(msg)
			}
			changed = true
			results[target.resultIndex].Replaced = true
		}
		if !changed || opts.SkipTidy {
			continue
		}
		if err := runTidy(modDir, opts); err != nil {
			msg := fmt.Sprintf("go mod tidy in %s: %v", modDir, err)
			if opts.TolerateReplaceErrors {
				opts.warn(msg)
				continue
			}
			return errors.New(msg)
		}
	}
	return nil
}

func runTidy(modDir string, opts Options) error {
	if opts.RunTidy != nil {
		return opts.RunTidy(modDir)
	}
	cmd := exec.Command("go", "mod", "tidy")
	cmd.Dir = modDir
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func replaceEquivalent(cm scan.Module, modDir, depPath, extDir string) bool {
	for _, r := range cm.Replaces {
		if r.OldPath != depPath || r.NewPath == "" || r.NewVersion != "" {
			continue
		}
		np := r.NewPath
		if !filepath.IsAbs(np) {
			np = filepath.Join(modDir, np)
		}
		if samePath(np, extDir) {
			return true
		}
	}
	return false
}

func (o Options) warn(msg string) {
	if o.Warn != nil {
		o.Warn(msg)
	}
}

func externalRel(consumerTop, externalPath string) (string, error) {
	rel, err := filepath.Rel(consumerTop, externalPath)
	if err != nil {
		return "", err
	}
	rel = filepath.ToSlash(rel)
	if !strings.HasPrefix(rel, ".") {
		rel = "./" + rel
	}
	return rel, nil
}

func existingExternalForDep(consumerTop, depMain string) ([]string, error) {
	externalRoot := filepath.Join(consumerTop, "external")
	entries, err := worktree.List(depMain)
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, e := range entries {
		if e.IsMain || !worktree.IsLinked(e.Path) || !isUnder(externalRoot, e.Path) {
			continue
		}
		if st, err := os.Stat(e.Path); err != nil || !st.IsDir() {
			continue
		}
		paths = append(paths, filepath.Clean(e.Path))
	}
	sort.Strings(paths)
	return paths, nil
}

func isUnder(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) || filepath.IsAbs(rel) {
		return false
	}
	return true
}

func ensureGitignoreExternal(top string) error {
	path := filepath.Join(top, ".gitignore")
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("read .gitignore: %w", err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(line) == "/external" {
			return nil
		}
	}
	content := string(data)
	if len(content) > 0 && !strings.HasSuffix(content, "\n") {
		content += "\n"
	}
	content += "/external\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return fmt.Errorf("write .gitignore: %w", err)
	}
	return nil
}

func pickExternalAutoPath(consumerTop, basename string) (string, error) {
	for suffix := 0; suffix < 100; suffix++ {
		name := basename
		if suffix > 0 {
			name = fmt.Sprintf("%s-%d", name, suffix)
		}
		path := filepath.Join(consumerTop, "external", name)
		if _, err := os.Stat(path); err == nil {
			continue
		} else if !os.IsNotExist(err) {
			return "", fmt.Errorf("stat external path %s: %w", path, err)
		}
		return path, nil
	}
	return "", fmt.Errorf("could not find available external worktree path after 99 attempts")
}

func pickExternalAutoBranch(depMain, pathToken, date string) (string, error) {
	preferred := pathToken + "-" + date
	for suffix := 0; suffix < 100; suffix++ {
		branch := preferred
		if suffix > 0 {
			branch = fmt.Sprintf("%s-%d", preferred, suffix)
		}
		if !branchExists(depMain, branch) {
			return branch, nil
		}
	}
	return "", fmt.Errorf("could not find available external branch name after 99 attempts")
}

func branchExists(repo, branch string) bool {
	return exec.Command("git", "-C", repo, "rev-parse", "--verify", "refs/heads/"+branch).Run() == nil
}

func shortHEAD(repo string) (string, error) {
	out, err := exec.Command("git", "-C", repo, "rev-parse", "--short=7", "HEAD").Output()
	if err != nil {
		return "", fmt.Errorf("git rev-parse --short=7 HEAD: %w", err)
	}
	return strings.TrimSpace(string(out)), nil
}

func resolveWrkDate() string {
	if v := os.Getenv("WRK_DATE"); v != "" {
		return v
	}
	return time.Now().Format("2006-01-02")
}

func sanitizeBranchToken(branch string) string {
	return strings.ReplaceAll(branch, "/", "-")
}
