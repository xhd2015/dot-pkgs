package cmd

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/xhd2015/dot-pkgs/go-pkgs/terminal/cmd/models"
)

type cmdFzfGolden struct {
	Fzf   string `json:"fzf"`
	Args  string `json:"args"`
	Cases []struct {
		Name     string   `json:"name"`
		Query    string   `json:"query"`
		Lines    []string `json:"lines"`
		Expected []string `json:"expected"`
	} `json:"cases"`
}

func cmdGoldenCandidates(lines []string) []models.CatalogItem {
	base := time.Now()
	items := make([]models.CatalogItem, 0, len(lines))
	for i, line := range lines {
		items = append(items, models.CatalogItem{
			Command:  line,
			Source:   "history",
			Detail:   "bash",
			LastUsed: base.Add(-time.Duration(i) * time.Second).Format(time.RFC3339),
		})
	}
	return items
}

func cmdRankedCommands(query string, items []models.CatalogItem) []models.CatalogItem {
	q := cmdParseQuery(query)
	return rankCandidates(mergeCandidates(items), q, q.positive())
}

func TestCmdSuggestFzfGolden(t *testing.T) {
	raw, err := os.ReadFile("testdata/cmd-fzf-golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var golden cmdFzfGolden
	if err := json.Unmarshal(raw, &golden); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(golden.Fzf, "0.57.0") {
		t.Fatalf("golden was generated from fzf %q, want 0.57.0", golden.Fzf)
	}
	for _, c := range golden.Cases {
		t.Run(c.Name, func(t *testing.T) {
			items := cmdRankedCommands(c.Query, cmdGoldenCandidates(c.Lines))
			got := make([]string, 0, len(items))
			for _, item := range items {
				got = append(got, item.Command)
			}
			if strings.Join(got, "|") != strings.Join(c.Expected, "|") {
				t.Fatalf("query %q on %v\n got %v\nwant %v", c.Query, c.Lines, got, c.Expected)
			}
		})
	}
}

func cmdMatchedIndexes(spans []models.Span) []int {
	out := []int{}
	at := 0
	for _, span := range spans {
		n := len([]rune(span.Text))
		if span.Matched {
			for k := 0; k < n; k++ {
				out = append(out, at+k)
			}
		}
		at += n
	}
	return out
}

func TestCmdSuggestReviewedSpans(t *testing.T) {
	cases := []struct{ name, query string }{
		{"fuzzy-v2", "gs"},
		{"exact", "'gs"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			items := cmdRankedCommands(c.query, cmdGoldenCandidates([]string{"xgs", "xgs gs"}))
			if len(items) != 2 || items[0].Command != "xgs gs" || items[1].Command != "xgs" {
				t.Fatalf("order = %v", items)
			}
			got := cmdMatchedIndexes(items[0].Spans)
			if len(got) != 2 || got[0] != 4 || got[1] != 5 {
				t.Fatalf("highlight of %q = %v, want [4 5]", items[0].Command, got)
			}
		})
	}
}

func TestCmdSuggestCounterIsMatchedOverCandidates(t *testing.T) {
	items := mergeCandidates(cmdGoldenCandidates([]string{"rsync -a", "ls", "gs"}))
	q := cmdParseQuery("s")
	ranked := rankCandidates(items, q, q.positive())
	if len(items) != 3 || len(ranked) != 3 {
		t.Fatalf("matched=%d candidates=%d", len(ranked), len(items))
	}
}

func TestCmdSuggestKeepsRunMetadataButNewerShellTime(t *testing.T) {
	runAt := time.Now().Add(-time.Hour)
	shellAt := time.Now().Add(-time.Minute)
	items := mergeCandidates([]models.CatalogItem{
		{Command: "gs", Source: "recent", RunID: "20260101-000000-000000000-aaaa", Status: "exited", At: runAt.Format(time.RFC3339), LastUsed: runAt.Format(time.RFC3339)},
		{Command: "gs", Source: "history", Detail: "bash", LastUsed: shellAt.Format(time.RFC3339)},
	})
	if len(items) != 1 {
		t.Fatalf("dedupe = %v", items)
	}
	ranked := cmdRankedCommands("gs", items)
	if len(ranked) != 1 {
		t.Fatalf("ranked = %v", ranked)
	}
	item := ranked[0]
	if item.RunID != "20260101-000000-000000000-aaaa" || item.Status != "exited" {
		t.Fatalf("run metadata lost: %+v", item)
	}
	if item.LastUsed != shellAt.Format(time.RFC3339) {
		t.Fatalf("lastUsed = %q, want the newer shell time", item.LastUsed)
	}
	if item.At != runAt.Format(time.RFC3339) {
		t.Fatalf("run At changed: %q", item.At)
	}
}

func TestCmdSuggestMultiTermSpans(t *testing.T) {
	items := cmdRankedCommands("gs zz", cmdGoldenCandidates([]string{"echo gs zz verify684"}))
	if len(items) != 1 {
		t.Fatalf("items = %+v", items)
	}
	got := cmdMatchedIndexes(items[0].Spans)
	want := []int{5, 6, 8, 9}
	if len(got) != len(want) {
		t.Fatalf("highlight = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("highlight = %v, want %v", got, want)
		}
	}
}
