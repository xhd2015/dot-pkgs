package pprof

import (
	"strings"
	"testing"
)

func TestWriteSkillRendersCommandPrefix(t *testing.T) {
	for _, command := range []string{"dsh-go server pprof", "eluc server pprof"} {
		var output strings.Builder
		if err := WriteSkill(&output, SkillOptions{CommandPrefix: command}); err != nil {
			t.Fatal(err)
		}
		want := strings.ReplaceAll(skillMarkdown, "__PPROF_CLI__", command)
		if out := output.String(); out != want || !strings.HasPrefix(out, "---\nname: server-pprof\n") ||
			!strings.Contains(out, command+" allocs --seconds 90") || !strings.Contains(out, command+" heap --seconds 90") {
			t.Fatalf("unexpected skill for %q", command)
		}
	}
}

func TestPprofHelpAdvertisesSkillAndMemoryIntervals(t *testing.T) {
	if !strings.Contains(Help("example server pprof", ""), "example server pprof --skill") {
		t.Fatal("missing offline skill help")
	}
	for _, action := range []string{"heap", "allocs"} {
		if !strings.Contains(Help("example server pprof", action), "--seconds N") {
			t.Fatalf("missing interval help for %s", action)
		}
	}
}
