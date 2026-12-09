package fuzzy

import (
	"strings"
	"testing"
)

// matchedIndexes flattens a Result's spans back into rune indexes.
func matchedIndexes(r Result) []int {
	out := []int{}
	i := 0
	for _, s := range r.Spans {
		n := len([]rune(s.Text))
		if s.Matched {
			for k := 0; k < n; k++ {
				out = append(out, i+k)
			}
		}
		i += n
	}
	return out
}

func spansJoin(r Result) string {
	var b strings.Builder
	for _, s := range r.Spans {
		b.WriteString(s.Text)
	}
	return b.String()
}

func TestMatchV2PrefersBoundaryOccurrence(t *testing.T) {
	// fzf v2 picks the second "gs" in "xgs gs" because it starts a word; the
	// v1 alignment stops at the first, which is exactly why MatchV2 exists.
	res := MatchV2("xgs gs", "gs")
	if !res.OK || res.Score != 62 {
		t.Fatalf("MatchV2(xgs gs) = %+v, want OK 62", res)
	}
	if got := matchedIndexes(res); len(got) != 2 || got[0] != 4 || got[1] != 5 {
		t.Fatalf("MatchV2(xgs gs) positions = %v, want [4 5]", got)
	}
	if got := MatchV2("xgs", "gs"); !got.OK || got.Score != 36 {
		t.Fatalf("MatchV2(xgs) = %+v, want OK 36", got)
	}
	// Match keeps the v1 alignment, so the two scores stay equal there.
	old := Match("xgs gs", "gs")
	if !old.OK || old.Score != 36 {
		t.Fatalf("Match(xgs gs) = %+v, want OK 36 (v1)", old)
	}
}

func TestMatchV2ScoresAndSpans(t *testing.T) {
	cases := []struct {
		hay, query string
		score      int
		want       []int
	}{
		{"abc", "abc", 88, []int{0, 1, 2}},
		{"git status", "gs", 57, []int{0, 4}},
		{"GS", "GS", 62, []int{0, 1}},
	}
	for _, c := range cases {
		res := MatchV2(c.hay, c.query)
		if !res.OK || res.Score != c.score {
			t.Fatalf("MatchV2(%q,%q) = %+v, want OK %d", c.hay, c.query, res, c.score)
		}
		if got := matchedIndexes(res); len(got) != len(c.want) {
			t.Fatalf("MatchV2(%q,%q) positions = %v, want %v", c.hay, c.query, got, c.want)
		}
		if spansJoin(res) != c.hay {
			t.Fatalf("spans of %q join to %q", c.hay, spansJoin(res))
		}
	}
	if got := MatchV2("xgs gs", "gs"); got.Spans[0].Text != "xgs " || !got.Spans[1].Matched {
		t.Fatalf("spans = %+v", got.Spans)
	}
}

func TestMatchV2CaseSensitiveOption(t *testing.T) {
	if res := MatchV2("GS", "gs"); !res.OK {
		t.Fatalf("case-insensitive MatchV2 must match: %+v", res)
	}
	if res := MatchV2("GS", "gs", WithCaseSensitive()); res.OK {
		t.Fatalf("case-sensitive MatchV2 must not match: %+v", res)
	}
}

func TestExactMatchScoresChosenOccurrence(t *testing.T) {
	// 'gs must find the boundary occurrence, not the first one.
	res := ExactMatch("xgs gs", "gs")
	if !res.OK || res.Score != 62 {
		t.Fatalf("ExactMatch(xgs gs) = %+v, want OK 62", res)
	}
	if got := matchedIndexes(res); len(got) != 2 || got[0] != 4 {
		t.Fatalf("ExactMatch positions = %v, want starting at 4", got)
	}
	if got := ExactMatch("xgs", "gs"); !got.OK || got.Score != 36 {
		t.Fatalf("ExactMatch(xgs) = %+v, want OK 36", got)
	}
	if res := ExactMatch("gs x", "zz"); res.OK {
		t.Fatalf("ExactMatch must miss an absent query: %+v", res)
	}
}

func TestAnchoredMatchers(t *testing.T) {
	if res := PrefixMatch(" gs xx", "gs"); !res.OK || res.Score != 62 {
		t.Fatalf("PrefixMatch = %+v, want OK 62", res)
	}
	if res := PrefixMatch("x gs", "gs"); res.OK {
		t.Fatalf("PrefixMatch must not match in the middle: %+v", res)
	}
	if res := SuffixMatch("xx gs ", "gs"); !res.OK || res.Score != 62 {
		t.Fatalf("SuffixMatch = %+v, want OK 62", res)
	}
	if res := SuffixMatch("gs xx", "gs"); res.OK {
		t.Fatalf("SuffixMatch must not match at the start: %+v", res)
	}
	if res := EqualMatch("  gs  ", "gs"); !res.OK || res.Score != 62 {
		t.Fatalf("EqualMatch = %+v, want OK 62", res)
	}
	if res := EqualMatch("gs x", "gs"); res.OK {
		t.Fatalf("EqualMatch must require the whole text: %+v", res)
	}
	// Word boundaries are required by the quoted form.
	if res := ExactMatchBoundary("x gs", "gs"); !res.OK {
		t.Fatalf("ExactMatchBoundary = %+v, want OK", res)
	}
	if res := ExactMatchBoundary("xgs", "gs"); res.OK {
		t.Fatalf("ExactMatchBoundary must reject a mid-word hit: %+v", res)
	}
}

func TestDelimiterBonusMatchesFzf(t *testing.T) {
	// fzf gives the boundary bonus to a delimiter at the start of a line, so
	// "/" scores 36, not 32. This is the bonusFor rule that the engine relies
	// on for path-like commands.
	if res := PrefixMatch("/x", "/"); !res.OK || res.Score != 36 {
		t.Fatalf("PrefixMatch(/x, /) = %+v, want OK 36", res)
	}
	if res := MatchV2("/x", "/"); !res.OK || res.Score != 36 {
		t.Fatalf("MatchV2(/x, /) = %+v, want OK 36", res)
	}
}
