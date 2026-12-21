package cmd

import (
	"strings"

	"github.com/xhd2015/dot-pkgs/go-pkgs/fuzzy"
	"github.com/xhd2015/dot-pkgs/go-pkgs/terminal/cmd/models"
)

// cmdTermKind is one fzf query term: plain fuzzy, or an anchored exact form.
type cmdTermKind int

const (
	cmdTermFuzzy cmdTermKind = iota
	cmdTermExact
	cmdTermExactBoundary
	cmdTermPrefix
	cmdTermSuffix
	cmdTermEqual
)

type cmdTerm struct {
	kind      cmdTermKind
	inv       bool
	text      string
	sensitive bool
}

// cmdQuery is fzf's pattern: a list of AND-ed term sets, each set an OR group
// of terms. Case sensitivity is per term, like fzf's smart case.
type cmdQuery struct {
	sets [][]cmdTerm
}

// cmdFzfSeparators is fzf's default delimiter set. Passing it keeps the
// package's own default separator list (-, _, ., /) from changing scores.
var cmdFzfSeparators = []rune("/,:;|")

// cmdParseQuery reads fzf's query syntax: `!` negates, `'` is exact, `'x'` is
// an exact whole-word match, `^` prefixes, `$` suffixes, `|` ORs the
// neighbours, and `\ ` escapes a space. A term with an uppercase rune is
// matched case-sensitively; every other term ignores case.
func cmdParseQuery(raw string) cmdQuery {
	s := strings.ReplaceAll(raw, "\\ ", "\t")
	// fzf splits on spaces only; an escaped space survives as a tab inside the
	// token and is restored below.
	tokens := strings.FieldsFunc(s, func(r rune) bool { return r == ' ' })
	var q cmdQuery
	var set []cmdTerm
	switchSet := false
	afterBar := false
	for _, token := range tokens {
		text := strings.ReplaceAll(token, "\t", " ")
		lower := strings.ToLower(text)
		sensitive := text != lower
		if !sensitive {
			text = lower
		}
		if len(set) > 0 && !afterBar && text == "|" {
			switchSet = false
			afterBar = true
			continue
		}
		afterBar = false
		kind, inv := cmdTermFuzzy, false
		if strings.HasPrefix(text, "!") {
			inv, kind, text = true, cmdTermExact, text[1:]
		}
		if text != "$" && strings.HasSuffix(text, "$") {
			kind, text = cmdTermSuffix, text[:len(text)-1]
		}
		if len(text) > 2 && strings.HasPrefix(text, "'") && strings.HasSuffix(text, "'") {
			kind, text = cmdTermExactBoundary, text[1:len(text)-1]
		} else if strings.HasPrefix(text, "'") {
			// A leading quote flips exactness; on a negated term that means
			// back to fuzzy, which is how fzf treats `!'x`.
			if inv {
				kind = cmdTermFuzzy
			} else {
				kind = cmdTermExact
			}
			text = text[1:]
		} else if strings.HasPrefix(text, "^") {
			if kind == cmdTermSuffix {
				kind = cmdTermEqual
			} else {
				kind = cmdTermPrefix
			}
			text = text[1:]
		}
		if text == "" {
			continue
		}
		if switchSet {
			q.sets = append(q.sets, set)
			set = nil
		}
		set = append(set, cmdTerm{kind: kind, inv: inv, text: text, sensitive: sensitive})
		switchSet = true
	}
	if len(set) > 0 {
		q.sets = append(q.sets, set)
	}
	return q
}

// positive reports whether the query can score anything. A query of only
// negations (or no terms at all) matches everything at zero, and fzf then
// keeps the input order instead of applying the length tiebreak.
func (q cmdQuery) positive() bool {
	for _, set := range q.sets {
		for _, term := range set {
			if !term.inv {
				return true
			}
		}
	}
	return false
}

func (t cmdTerm) options() []fuzzy.Option {
	opts := []fuzzy.Option{fuzzy.WithSeparators(cmdFzfSeparators)}
	if t.sensitive {
		opts = append(opts, fuzzy.WithCaseSensitive())
	}
	return opts
}

func (t cmdTerm) match(hay string) fuzzy.Result {
	switch t.kind {
	case cmdTermExact:
		return fuzzy.ExactMatch(hay, t.text, t.options()...)
	case cmdTermExactBoundary:
		return fuzzy.ExactMatchBoundary(hay, t.text, t.options()...)
	case cmdTermPrefix:
		return fuzzy.PrefixMatch(hay, t.text, t.options()...)
	case cmdTermSuffix:
		return fuzzy.SuffixMatch(hay, t.text, t.options()...)
	case cmdTermEqual:
		return fuzzy.EqualMatch(hay, t.text, t.options()...)
	default:
		return fuzzy.MatchV2(hay, t.text, t.options()...)
	}
}

// cmdMatch scores one candidate against the query and returns the runes that
// produced the score. fzf's aggregation: a positive term that matches ends its
// set with that score; a satisfied negation only marks the set matched with
// zero and never preempts a later positive alternative.
func (q cmdQuery) cmdMatch(hay string) (int, []models.Span, bool) {
	if len(q.sets) == 0 {
		return 0, nil, true
	}
	total := 0
	var groups [][]fuzzy.Span
	for _, set := range q.sets {
		setScore := 0
		setOK := false
		var setSpans []fuzzy.Span
		for _, term := range set {
			res := term.match(hay)
			if res.OK {
				if term.inv {
					continue
				}
				setScore, setSpans, setOK = res.Score, res.Spans, true
				break
			}
			if term.inv {
				setScore, setSpans, setOK = 0, nil, true
				continue
			}
		}
		if !setOK {
			return 0, nil, false
		}
		total += setScore
		if len(setSpans) > 0 {
			groups = append(groups, setSpans)
		}
	}
	return total, cmdMergeSpans(hay, groups), true
}

// cmdMergeSpans unions per-term span lists into one palette span list. Each
// group covers the whole command and therefore starts at offset zero; walking
// one shared offset would push every term after the first past the end of the
// line, which is how a `gs zz` query ended up highlighting only `gs`.
func cmdMergeSpans(hay string, groups [][]fuzzy.Span) []models.Span {
	if len(groups) == 0 {
		return nil
	}
	runes := []rune(hay)
	marked := make([]bool, len(runes))
	for _, spans := range groups {
		at := 0
		for _, span := range spans {
			n := len([]rune(span.Text))
			if span.Matched {
				for k := 0; k < n && at+k < len(marked); k++ {
					marked[at+k] = true
				}
			}
			at += n
		}
	}
	return cmdSpansFromMarked(runes, marked)
}

func cmdSpansFromMarked(runes []rune, marked []bool) []models.Span {
	if len(runes) == 0 {
		return nil
	}
	out := make([]models.Span, 0, 8)
	var b strings.Builder
	cur := marked[0]
	for i, r := range runes {
		if marked[i] != cur {
			out = append(out, models.Span{Text: b.String(), Matched: cur})
			b.Reset()
			cur = marked[i]
		}
		b.WriteRune(r)
	}
	out = append(out, models.Span{Text: b.String(), Matched: cur})
	return out
}
