package gitp2p

import (
	"context"
	"strings"
	"testing"
)

func TestParseGitVersion(t *testing.T) {
	cases := []struct {
		out  string
		want GitVersion
		ok   bool
	}{
		{"git version 2.45.2\n", GitVersion{2, 45, 2}, true},
		{"git version 2.39.3 (Apple Git-146)", GitVersion{2, 39, 3}, true},
		{"git version 2.30.2", GitVersion{2, 30, 2}, true},
		{"git version 2.17.0", GitVersion{2, 17, 0}, true},
		{"git version 2.5.0.windows.1", GitVersion{2, 5, 0}, true},
		{"git version 2.5", GitVersion{2, 5, 0}, true},
		{"nonsense", GitVersion{}, false},
		{"", GitVersion{}, false},
	}
	for _, c := range cases {
		got, ok := ParseGitVersion(c.out)
		if ok != c.ok || (ok && got != c.want) {
			t.Errorf("ParseGitVersion(%q) = %v, %v; want %v, %v", c.out, got, ok, c.want, c.ok)
		}
	}
}

func TestCompareGitVersion(t *testing.T) {
	for _, c := range []struct {
		v         string
		threshold string
		want      int
	}{
		{"2.16.9", "2.17", -1},
		{"2.17.0", "2.17", 0},
		{"2.17.1", "2.17", 1},
		{"2.30.1", "2.30.2", -1},
		{"2.30.2", "2.30.2", 0},
		{"2.31.0", "2.30.2", 1},
		{"3.0.0", "2.30.2", 1},
		{"1.9.0", "2.17", -1},
	} {
		v, ok := ParseGitVersion("git version " + c.v)
		if !ok {
			t.Fatalf("cannot parse %q", c.v)
		}
		if got := CompareGitVersion(v, c.threshold); got != c.want {
			t.Errorf("CompareGitVersion(%s, %s) = %d, want %d", c.v, c.threshold, got, c.want)
		}
	}
}

func TestGitVersionLevel(t *testing.T) {
	defer func(orig func() (GitVersion, error)) { detectGitVersion = orig }(detectGitVersion)

	cases := []struct {
		version string
		level   string
		substr  string
	}{
		{"2.16.9", "fail", "older than the minimum required 2.17"},
		{"2.17.0", "warn", "older than the recommended 2.30.2"},
		{"2.30.1", "warn", "older than the recommended 2.30.2"},
		{"2.30.2", "ok", ""},
		{"2.45.2", "ok", ""},
	}
	for _, c := range cases {
		v, ok := ParseGitVersion("git version " + c.version)
		if !ok {
			t.Fatal(c.version)
		}
		detectGitVersion = func() (GitVersion, error) { return v, nil }
		level, message, got := GitVersionLevel()
		if level != c.level {
			t.Errorf("version %s: level = %q, want %q", c.version, level, c.level)
		}
		if got != v {
			t.Errorf("version %s: returned version = %v", c.version, got)
		}
		if c.substr != "" && !strings.Contains(message, c.substr) {
			t.Errorf("version %s: message = %q, want it to mention %q", c.version, message, c.substr)
		}
		if c.level == "ok" && message != "" {
			t.Errorf("version %s: ok level must not carry a message: %q", c.version, message)
		}
	}
}

// TestSyncReportsStagesInOrder: a caller that passes OnStage hears about local,
// classified and sending as they happen, not all at once at the end.
func TestSyncReportsStagesInOrder(t *testing.T) {
	local, remote := pair(t)
	writeFile(t, local, "mod.txt", "changed\n")

	var stages []string
	opts := syncOpts(local, remote, &dirUploader{dir: remote})
	opts.OnStage = func(stage string, res SyncResult) { stages = append(stages, stage) }
	if _, err := Sync(context.Background(), opts); err != nil {
		t.Fatalf("sync: %v", err)
	}
	want := []string{"local", "classified", "sending"}
	if got := strings.Join(stages, ","); got != strings.Join(want, ",") {
		t.Fatalf("stages = %v, want %v", stages, want)
	}
}
