package gitp2p

import (
	"fmt"
	"os/exec"
	"strconv"
	"strings"
)

// MinGitVersion is the oldest git that runs every gitp2p workflow: creating a
// parent worktree over existing nested checkouts needs `git worktree move`, and
// cleaning an interrupted one up needs `git worktree remove` — both added in
// git 2.17.
const MinGitVersion = "2.17"

// RecommendedGitVersion is the newest git version gitp2p was actually
// exercised against. Older gits still work but are untested.
const RecommendedGitVersion = "2.30.2"

// GitVersion is a parsed `git --version`.
type GitVersion struct {
	Major int
	Minor int
	Patch int
}

// String renders the version the way git does ("2.45.2").
func (v GitVersion) String() string {
	return fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch)
}

// ParseGitVersion reads the output of `git --version`:
//
//	git version 2.45.2
//	git version 2.39.3 (Apple Git-146)
func ParseGitVersion(out string) (GitVersion, bool) {
	fields := strings.Fields(out)
	for i, f := range fields {
		if strings.EqualFold(f, "version") && i+1 < len(fields) {
			return parseGitVersionNumber(fields[i+1])
		}
	}
	return GitVersion{}, false
}

func parseGitVersionNumber(s string) (GitVersion, bool) {
	parts := strings.Split(s, ".")
	if len(parts) < 2 {
		return GitVersion{}, false
	}
	nums := make([]int, 0, 3)
	for i := 0; i < 3; i++ {
		if i >= len(parts) {
			nums = append(nums, 0)
			continue
		}
		digits := parts[i]
		for j, r := range digits {
			if r < '0' || r > '9' {
				digits = digits[:j]
				break
			}
		}
		n, err := strconv.Atoi(digits)
		if err != nil {
			if i < 2 {
				return GitVersion{}, false
			}
			n = 0
		}
		nums = append(nums, n)
	}
	return GitVersion{Major: nums[0], Minor: nums[1], Patch: nums[2]}, true
}

// CompareGitVersion returns -1, 0 or 1 as v is older than, equal to or newer
// than the threshold ("2.30.2"). An unparsable threshold compares as equal.
func CompareGitVersion(v GitVersion, threshold string) int {
	t, ok := parseGitVersionNumber(threshold)
	if !ok {
		return 0
	}
	if v.Major != t.Major {
		if v.Major < t.Major {
			return -1
		}
		return 1
	}
	if v.Minor != t.Minor {
		if v.Minor < t.Minor {
			return -1
		}
		return 1
	}
	if v.Patch != t.Patch {
		if v.Patch < t.Patch {
			return -1
		}
		return 1
	}
	return 0
}

// detectGitVersion runs `git --version` on this machine. It is a variable so
// tests can pin a version without depending on the installed git.
var detectGitVersion = func() (GitVersion, error) {
	out, err := exec.Command("git", "--version").Output()
	if err != nil {
		return GitVersion{}, fmt.Errorf("git --version: %w", err)
	}
	v, ok := ParseGitVersion(string(out))
	if !ok {
		return GitVersion{}, fmt.Errorf("cannot parse git version %q", strings.TrimSpace(string(out)))
	}
	return v, nil
}

// GitVersionLevel classifies the git installed on this machine against
// MinGitVersion and RecommendedGitVersion.
//
// level is "ok", "warn" or "fail". message is the sentence to show a user (it
// is empty when level is "ok"), and version is the parsed version — the zero
// value when git itself could not be run.
func GitVersionLevel() (level, message string, version GitVersion) {
	v, err := detectGitVersion()
	if err != nil {
		return "fail",
			"git is required but could not be run (" + err.Error() + "); install git " + MinGitVersion + " or newer",
			v
	}
	if CompareGitVersion(v, MinGitVersion) < 0 {
		return "fail", fmt.Sprintf(
			"git %s is older than the minimum required %s (recommended %s); upgrade git on the server",
			v, MinGitVersion, RecommendedGitVersion), v
	}
	if CompareGitVersion(v, RecommendedGitVersion) < 0 {
		return "warn", fmt.Sprintf(
			"git %s is older than the recommended %s (minimum %s); upgrade git for best performance",
			v, RecommendedGitVersion, MinGitVersion), v
	}
	return "ok", "", v
}
