package overlay

// Subsequence autocomplete scoring for the `:` command palette (QW-1).
// Operators type `:apitk` and expect `:api-tokens`; prefix-only matching
// used to leave them stranded on typos. FuzzyRank keeps prefix matches
// as first-class citizens so `:us` still lands on `:users` before any
// subsequence candidate.

import (
	"sort"
	"strings"
)

// FuzzyScore rates candidate against input using subsequence matching.
// Returns (score, true) when input's characters appear in order inside
// candidate; (0, false) otherwise. Tighter matched spans + a prefix bonus
// (match starts at candidate[0]) + case-preserving matches score higher.
// Empty input returns (0, true) so callers can treat "no filter" uniformly.
//
// Works on rune slices rather than byte-indexed strings so length-changing
// unicode casefolds (e.g., `Ⱥ`→`ⱥ` — 2 bytes → 3 bytes) can't blow the
// candidate string index past its bounds.
func FuzzyScore(input, candidate string) (int, bool) {
	if input == "" {
		return 0, true
	}
	ri := []rune(input)
	rc := []rune(candidate)
	li := []rune(strings.ToLower(input))
	lc := []rune(strings.ToLower(candidate))

	firstIdx, lastIdx := -1, -1
	caseMatches := 0
	ii := 0
	for ci := 0; ci < len(lc) && ii < len(li); ci++ {
		if lc[ci] != li[ii] {
			continue
		}
		if firstIdx == -1 {
			firstIdx = ci
		}
		lastIdx = ci
		if ci < len(rc) && ii < len(ri) && rc[ci] == ri[ii] {
			caseMatches++
		}
		ii++
	}
	if ii < len(li) {
		return 0, false
	}
	span := lastIdx - firstIdx + 1
	score := 1000 - span
	if firstIdx == 0 {
		score += 50
	}
	score += caseMatches
	return score, true
}

// FuzzyRank orders candidates against input for `:` palette autocomplete:
//
//  1. Prefix matches (case-insensitive HasPrefix) always outrank subsequence
//     matches — an operator typing `:us` still lands on `:users` even though
//     `:authenticators` contains `u...s` as a subsequence.
//  2. Subsequence matches follow, ranked by FuzzyScore (tighter spans win).
//  3. Non-matches are dropped.
//
// Ties within a bucket break on shorter candidate first, then original list
// order. Empty / whitespace-only input returns a copy of candidates so the
// caller renders them in their canonical order (palette golden lock-in).
func FuzzyRank(input string, candidates []string) []string {
	if strings.TrimSpace(input) == "" {
		out := make([]string, len(candidates))
		copy(out, candidates)
		return out
	}
	li := strings.ToLower(input)

	type ranked struct {
		s      string
		score  int
		prefix bool
		idx    int
	}
	matches := make([]ranked, 0, len(candidates))
	for i, c := range candidates {
		if strings.HasPrefix(strings.ToLower(c), li) {
			// Big base so any prefix beats any subsequence. Shorter
			// candidates edge ahead so `:us` prefers `users` over
			// `usersomethinglong`. Case-preserving prefix gets a
			// tie-break nudge.
			score := 1_000_000 - len(c)
			if strings.HasPrefix(c, input) {
				score++
			}
			matches = append(matches, ranked{s: c, score: score, prefix: true, idx: i})
			continue
		}
		if s, ok := FuzzyScore(input, c); ok {
			matches = append(matches, ranked{s: c, score: s, prefix: false, idx: i})
		}
	}
	sort.SliceStable(matches, func(a, b int) bool {
		if matches[a].prefix != matches[b].prefix {
			return matches[a].prefix
		}
		if matches[a].score != matches[b].score {
			return matches[a].score > matches[b].score
		}
		if len(matches[a].s) != len(matches[b].s) {
			return len(matches[a].s) < len(matches[b].s)
		}
		return matches[a].idx < matches[b].idx
	})

	out := make([]string, len(matches))
	for i, m := range matches {
		out[i] = m.s
	}
	return out
}
