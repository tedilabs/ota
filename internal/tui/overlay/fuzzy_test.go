package overlay_test

// QW-1 — fuzzy subsequence matching for the `:` command palette.

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tedilabs/ota/internal/tui/overlay"
)

func Test_FuzzyRank_ExactWins(t *testing.T) {
	t.Parallel()
	got := overlay.FuzzyRank("users", []string{"users", "user", "authenticators"})
	require.NotEmpty(t, got)
	assert.Equal(t, "users", got[0],
		"exact match must sort first")
}

func Test_FuzzyRank_PrefixBeatsSubsequence(t *testing.T) {
	t.Parallel()
	// `us` is a prefix of `users` and a subsequence of `authenticators`.
	got := overlay.FuzzyRank("us", []string{"authenticators", "users"})
	require.NotEmpty(t, got)
	assert.Equal(t, "users", got[0],
		"prefix match must outrank subsequence match")
}

func Test_FuzzyRank_SubsequenceWorks_APITokens(t *testing.T) {
	t.Parallel()
	// The QW-1 spec example: `:apitk` should land on `:api-tokens`.
	got := overlay.FuzzyRank("apitk", []string{"users", "api-tokens", "authenticators"})
	require.NotEmpty(t, got)
	assert.Equal(t, "api-tokens", got[0],
		"apitk must subsequence-match api-tokens")
}

func Test_FuzzyRank_SubsequenceWorks_GroupRules(t *testing.T) {
	t.Parallel()
	// The QW-1 spec example: `:grules` should land on `:grouprules`.
	got := overlay.FuzzyRank("grules", []string{"users", "grouprules", "policies"})
	require.NotEmpty(t, got)
	assert.Equal(t, "grouprules", got[0],
		"grules must subsequence-match grouprules")
}

func Test_FuzzyRank_CaseInsensitive(t *testing.T) {
	t.Parallel()
	got := overlay.FuzzyRank("USERS", []string{"users", "groups"})
	require.NotEmpty(t, got)
	assert.Equal(t, "users", got[0],
		"uppercase input must still match lowercase candidate")
}

func Test_FuzzyRank_EmptyInput_ReturnsAllUnchanged(t *testing.T) {
	t.Parallel()
	in := []string{"users", "groups", "grouprules"}
	got := overlay.FuzzyRank("", in)
	assert.Equal(t, in, got,
		"empty input must preserve the original hint order (palette golden)")

	got = overlay.FuzzyRank("   ", in)
	assert.Equal(t, in, got,
		"whitespace-only input must preserve the original hint order")
}

func Test_FuzzyRank_NoMatch_ReturnsEmpty(t *testing.T) {
	t.Parallel()
	got := overlay.FuzzyRank("zzz", []string{"users", "groups"})
	assert.Empty(t, got,
		"input with no subsequence must return an empty slice")
}

func Test_FuzzyRank_PrefixLengthTiebreak(t *testing.T) {
	t.Parallel()
	// Both start with `au`; the shorter candidate should sort first.
	got := overlay.FuzzyRank("au", []string{"authenticators", "authorization-servers"})
	require.Len(t, got, 2)
	assert.Equal(t, "authenticators", got[0],
		"among prefix ties, shorter candidate wins")
}

func Test_FuzzyScore_EmptyInput(t *testing.T) {
	t.Parallel()
	_, ok := overlay.FuzzyScore("", "users")
	assert.True(t, ok, "empty input always matches")
}

func Test_FuzzyScore_SubsequenceFails(t *testing.T) {
	t.Parallel()
	_, ok := overlay.FuzzyScore("xyz", "users")
	assert.False(t, ok, "input chars must appear in order in candidate")
}

func Test_FuzzyScore_TighterSpanScoresHigher(t *testing.T) {
	t.Parallel()
	// `us` in `users` (contiguous, span 2) beats `us` in `authenticators`
	// (u...s subseq crossing many chars, wider span).
	tight, ok := overlay.FuzzyScore("us", "users")
	require.True(t, ok)
	loose, ok := overlay.FuzzyScore("us", "authenticators")
	require.True(t, ok)
	assert.Greater(t, tight, loose,
		"tighter matched span must score higher")
}

// `Ⱥ` is 2 bytes; its lowercase `ⱥ` is 3 bytes. Byte-indexing on the
// lowercased form would walk past the original candidate's slice and
// panic. Rune-slice iteration keeps the indexes aligned.
func Test_FuzzyScore_UnicodeLengthChange(t *testing.T) {
	t.Parallel()
	assert.NotPanics(t, func() {
		_, _ = overlay.FuzzyScore("k", "Ⱥk")
	}, "length-changing unicode casefolds must not panic FuzzyScore")
	// The lowercased `ⱥk` still contains a `k`, so the match should succeed.
	score, ok := overlay.FuzzyScore("k", "Ⱥk")
	assert.True(t, ok, "`k` matches inside `Ⱥk` after rune-safe iteration")
	assert.Greater(t, score, 0)
}
