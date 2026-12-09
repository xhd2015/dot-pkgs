package fuzzy

import "unicode"

// ExactMatch is fzf's explicit exact term ('query): the query must occur
// contiguously, and the occurrence with the best boundary bonus is the one
// that scores. The scan stops at the first word-boundary occurrence, exactly
// like fzf's ExactMatchNaive.
func ExactMatch(haystack, query string, opts ...Option) Result {
	return exactMatch(haystack, query, false, opts...)
}

// ExactMatchBoundary is fzf's 'query' form: the occurrence must additionally
// start and end on a word boundary.
func ExactMatchBoundary(haystack, query string, opts ...Option) Result {
	return exactMatch(haystack, query, true, opts...)
}

// PrefixMatch is fzf's ^query form: the text must start with the query after
// leading whitespace, and the anchored occurrence carries the score.
func PrefixMatch(haystack, query string, opts ...Option) Result {
	cfg := applyOptions(opts)
	if query == "" {
		return emptyResult(haystack)
	}
	h, q := []rune(haystack), []rune(query)
	hFold, qFold := foldRunes(h, cfg.caseSensitive), foldRunes(q, cfg.caseSensitive)
	trimmed := 0
	for trimmed < len(h) && unicode.IsSpace(h[trimmed]) {
		trimmed++
	}
	if len(h)-trimmed < len(q) || !hasPrefixAt(hFold, qFold, trimmed) {
		return Result{OK: false}
	}
	score, idxs := calculateScore(h, hFold, qFold, trimmed, trimmed+len(q), cfg)
	return Result{OK: true, Score: score, Spans: spansFromIndexes(h, idxs)}
}

// SuffixMatch is fzf's query$ form: the text must end with the query before
// trailing whitespace, and the anchored occurrence carries the score.
func SuffixMatch(haystack, query string, opts ...Option) Result {
	cfg := applyOptions(opts)
	h, q := []rune(haystack), []rune(query)
	hFold, qFold := foldRunes(h, cfg.caseSensitive), foldRunes(q, cfg.caseSensitive)
	end := len(h)
	if len(q) == 0 || !unicode.IsSpace(q[len(q)-1]) {
		for end > 0 && unicode.IsSpace(h[end-1]) {
			end--
		}
	}
	start := end - len(q)
	if start < 0 || !hasPrefixAt(hFold, qFold, start) {
		return Result{OK: false}
	}
	score, idxs := calculateScore(h, hFold, qFold, start, end, cfg)
	return Result{OK: true, Score: score, Spans: spansFromIndexes(h, idxs)}
}

// EqualMatch is fzf's ^query$ form: the whole text, modulo surrounding
// whitespace, must equal the query.
func EqualMatch(haystack, query string, opts ...Option) Result {
	cfg := applyOptions(opts)
	if query == "" {
		return Result{OK: false}
	}
	h, q := []rune(haystack), []rune(query)
	hFold, qFold := foldRunes(h, cfg.caseSensitive), foldRunes(q, cfg.caseSensitive)
	if cfg.caseSensitive {
		qFold = q
	}
	start := 0
	if !unicode.IsSpace(q[0]) {
		for start < len(h) && unicode.IsSpace(h[start]) {
			start++
		}
	}
	end := len(h)
	if !unicode.IsSpace(q[len(q)-1]) {
		for end > start && unicode.IsSpace(h[end-1]) {
			end--
		}
	}
	if end-start != len(q) || !hasPrefixAt(hFold, qFold, start) {
		return Result{OK: false}
	}
	score := (scoreMatch+bonusBoundaryWhite)*len(q) + (bonusFirstCharMultiplier-1)*bonusBoundaryWhite
	idxs := make([]int, 0, len(q))
	for i := start; i < end; i++ {
		idxs = append(idxs, i)
	}
	return Result{OK: true, Score: score, Spans: spansFromIndexes(h, idxs)}
}

func exactMatch(haystack, query string, boundary bool, opts ...Option) Result {
	cfg := applyOptions(opts)
	if query == "" {
		return emptyResult(haystack)
	}
	h, q := []rune(haystack), []rune(query)
	if len(q) > len(h) {
		return Result{OK: false}
	}
	hFold, qFold := foldRunes(h, cfg.caseSensitive), foldRunes(q, cfg.caseSensitive)

	bonus := make([]int, len(h))
	prevClass := charWhite
	if cfg.pathScheme {
		prevClass = charDelimiter
	}
	for j := range h {
		class := classify(h[j], cfg)
		bonus[j] = bonusFor(prevClass, class, cfg)
		prevClass = class
	}

	bestPos, bestBonus := -1, -1
	for start := 0; start+len(q) <= len(h); start++ {
		if !hasPrefixAt(hFold, qFold, start) {
			continue
		}
		b := bonus[start]
		if boundary {
			if b < bonusBoundary ||
				(start > 0 && classify(h[start-1], cfg) > charDelimiter) ||
				(start+len(q) < len(h) && classify(h[start+len(q)], cfg) > charDelimiter) {
				continue
			}
		}
		if b > bestBonus {
			bestPos, bestBonus = start, b
		}
		// The first occurrence that starts on a word boundary cannot be
		// improved on by scanning further, which is where fzf stops.
		if b >= bonusBoundary {
			break
		}
	}
	if bestPos < 0 {
		return Result{OK: false}
	}
	end := bestPos + len(q)
	idxs := make([]int, 0, len(q))
	for i := bestPos; i < end; i++ {
		idxs = append(idxs, i)
	}
	if !boundary {
		score, scoreIdxs := calculateScore(h, hFold, qFold, bestPos, end, cfg)
		if len(scoreIdxs) == len(idxs) {
			idxs = scoreIdxs
		}
		return Result{OK: true, Score: score, Spans: spansFromIndexes(h, idxs)}
	}
	// fzf's boundary form scores the boundary itself and keeps underscores
	// ranked below every other boundary type.
	score := bestBonus
	deduct := bestBonus - bonusBoundary + 1
	if bestPos > 0 && h[bestPos-1] == '_' {
		score -= deduct + 1
		deduct = 1
	}
	if end < len(h) && h[end] == '_' {
		score -= deduct
	}
	score += scoreMatch*len(q) + bonusBoundaryWhite*(len(q)+1)
	return Result{OK: true, Score: score, Spans: spansFromIndexes(h, idxs)}
}

func hasPrefixAt(hFold, qFold []rune, start int) bool {
	if start < 0 || start+len(qFold) > len(hFold) {
		return false
	}
	for i, r := range qFold {
		if hFold[start+i] != r {
			return false
		}
	}
	return true
}
