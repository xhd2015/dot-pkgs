package fuzzy

import "sort"

// MatchV2 scores haystack against one literal query with fzf's v2 algorithm:
// a forward pass that records the boundary bonus of every position and a
// backward pass that keeps the globally best alignment, so a later occurrence
// at a word boundary can beat an earlier one inside a word.
//
// Match keeps the older first-subsequence alignment (fzf's v1 behaviour);
// callers that rank like fzf 0.57 should use MatchV2.
func MatchV2(haystack, query string, opts ...Option) Result {
	cfg := applyOptions(opts)
	if query == "" {
		return emptyResult(haystack)
	}
	h := []rune(haystack)
	q := []rune(query)
	ok, score, idxs := matchV2(h, q, cfg)
	if !ok {
		return Result{OK: false}
	}
	return Result{OK: true, Score: score, Spans: spansFromIndexes(h, idxs)}
}

// matchV2 is fzf's FuzzyMatchV2 over runes. It returns the matched rune
// indexes in ascending order.
func matchV2(hOrig, qOrig []rune, cfg config) (bool, int, []int) {
	m := len(qOrig)
	n := len(hOrig)
	if m == 0 {
		return true, 0, nil
	}
	if m > n {
		return false, 0, nil
	}
	hFold := foldRunes(hOrig, cfg.caseSensitive)
	qFold := foldRunes(qOrig, cfg.caseSensitive)

	// Phase 1: the boundary bonus of every position, and the first occurrence
	// of every pattern rune. No full occurrence means no match at all.
	bonus := make([]int, n)
	first := make([]int, m)
	for i := range first {
		first[i] = -1
	}
	prevClass := charWhite
	if cfg.pathScheme {
		prevClass = charDelimiter
	}
	pidx := 0
	for j := 0; j < n; j++ {
		class := classify(hOrig[j], cfg)
		bonus[j] = bonusFor(prevClass, class, cfg)
		prevClass = class
		if pidx < m && hFold[j] == qFold[pidx] {
			first[pidx] = j
			pidx++
		}
	}
	if pidx != m {
		return false, 0, nil
	}
	lastIdx := n - 1
	for lastIdx > 0 && hFold[lastIdx] != qFold[m-1] {
		lastIdx--
	}

	// Phase 2: the first pattern rune's row. h0 is the score of a match that
	// ends at a position; c0 is the length of the consecutive chunk there.
	h0 := make([]int, n)
	c0 := make([]int, n)
	prevH0 := 0
	inGap := false
	maxScore, maxScorePos := 0, 0
	for j := 0; j <= lastIdx; j++ {
		if hFold[j] == qFold[0] {
			score := scoreMatch + bonus[j]*bonusFirstCharMultiplier
			h0[j] = score
			c0[j] = 1
			if m == 1 && score > maxScore {
				maxScore, maxScorePos = score, j
				// A boundary hit is as good as the first row gets, the same
				// early exit fzf takes for a one-rune query.
				if bonus[j] >= bonusBoundary {
					break
				}
			}
			inGap = false
		} else {
			if inGap {
				h0[j] = maxInt(prevH0+scoreGapExtension, 0)
			} else {
				h0[j] = maxInt(prevH0+scoreGapStart, 0)
			}
			inGap = true
		}
		prevH0 = h0[j]
	}
	if m == 1 {
		return true, maxScore, []int{maxScorePos}
	}

	// Phase 3: every further pattern rune. Each row starts at the first place
	// its rune can appear, so a rune is never matched before the one in front
	// of it. h[i][j] is the best score for the first i+1 runes ending at j;
	// c[i][j] is the consecutive chunk length that produced it.
	h := make([][]int, m)
	c := make([][]int, m)
	for i := range h {
		h[i] = make([]int, n)
		c[i] = make([]int, n)
	}
	copy(h[0], h0)
	copy(c[0], c0)
	for i := 1; i < m; i++ {
		row, prevRow := h[i], h[i-1]
		cRow, cPrev := c[i], c[i-1]
		rowInGap := false
		for j := first[i]; j <= lastIdx; j++ {
			s1, s2, consecutive := 0, 0, 0
			if j > first[i] {
				if rowInGap {
					s2 = row[j-1] + scoreGapExtension
				} else {
					s2 = row[j-1] + scoreGapStart
				}
			}
			if hFold[j] == qFold[i] && j > 0 {
				s1 = prevRow[j-1] + scoreMatch
				consecutive = cPrev[j-1] + 1
				b := bonus[j]
				if consecutive > 1 {
					firstBonus := bonus[j-consecutive+1]
					if b >= bonusBoundary && b > firstBonus {
						consecutive = 1
					} else {
						b = maxInt(b, maxInt(bonusConsecutive, firstBonus))
					}
				}
				if s1+b < s2 {
					s1 += bonus[j]
					consecutive = 0
				} else {
					s1 += b
				}
			}
			cRow[j] = consecutive
			rowInGap = s1 < s2
			score := maxInt(maxInt(s1, s2), 0)
			if i == m-1 && score > maxScore {
				maxScore, maxScorePos = score, j
			}
			row[j] = score
		}
	}

	// Phase 4: walk back from the best end position, preferring the column
	// that ends a consecutive chunk when both moves explain the same score.
	pos := make([]int, 0, m)
	i, j := m-1, maxScorePos
	preferMatch := true
	for j >= first[0] && j >= 0 {
		row := i
		s := h[row][j]
		s1, s2 := 0, 0
		if row > 0 && j >= first[row] && j > 0 {
			s1 = h[row-1][j-1]
		}
		if j > first[row] {
			s2 = h[row][j-1]
		}
		if s > s1 && (s > s2 || (s == s2 && preferMatch)) {
			pos = append(pos, j)
			if row == 0 {
				break
			}
			i--
		}
		// fzf reads the chunk lengths of the row it just examined, not of the
		// row it moved up to.
		preferMatch = c[row][j] > 1 || (row+1 < m && j+1 < n && c[row+1][j+1] > 0)
		j--
	}
	sort.Ints(pos)
	return true, maxScore, pos
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
