package pathfmt

import (
	"os"
	"path/filepath"
	"testing"
)

func TestExpand(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	tests := map[string]string{
		"":              "",
		"~":             home,
		"~/.grok":       filepath.Join(home, ".grok"),
		"relative/path": "relative/path",
		"/tmp/path":     "/tmp/path",
		"~other/path":   "~other/path",
	}
	for input, want := range tests {
		if got := Expand(input); got != want {
			t.Errorf("Expand(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestFoldHomeAndExpandHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	project := filepath.Join(home, "Projects", "xhd2015", "eluc")
	tests := []struct {
		input string
		want  string
	}{
		{"", ""},
		{home, "~"},
		{project, "~/Projects/xhd2015/eluc"},
		{filepath.Join(home, "Projects", "xhd2015", "eluc") + string(filepath.Separator), "~/Projects/xhd2015/eluc"},
		{"/tmp/outside", "/tmp/outside"},
		{"relative/path", "relative/path"},
		{"~other/path", "~other/path"},
	}
	for _, tt := range tests {
		if got := FoldHome(tt.input); got != tt.want {
			t.Errorf("FoldHome(%q) = %q, want %q", tt.input, got, tt.want)
		}
	}

	expandTests := []struct {
		input string
		want  string
	}{
		{"", ""},
		{"~", home},
		{"~/Projects/xhd2015/eluc", project},
		{"/tmp/outside", "/tmp/outside"},
		{"~other/path", "~other/path"},
	}
	for _, tt := range expandTests {
		if got := ExpandHome(tt.input); got != tt.want {
			t.Errorf("ExpandHome(%q) = %q, want %q", tt.input, got, tt.want)
		}
	}

	for _, path := range []string{home, project, "/tmp/outside"} {
		if got := ExpandHome(FoldHome(path)); got != path {
			t.Errorf("round trip %q = %q", path, got)
		}
	}
}
