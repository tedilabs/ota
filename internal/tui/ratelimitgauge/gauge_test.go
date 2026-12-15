package ratelimitgauge_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tedilabs/ota/internal/domain"
	"github.com/tedilabs/ota/internal/tui/ratelimitgauge"
)

func Test_Model_View_EmptyState(t *testing.T) {
	t.Parallel()
	got := ratelimitgauge.NewModel().WithSize(80, 20).View()
	assert.Contains(t, got, "no rate-limit data yet",
		"gauge must render a placeholder before any snapshot arrives")
}

func Test_Model_Ingest_RendersCategory(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 7, 5, 12, 0, 0, 0, time.UTC)
	m := ratelimitgauge.NewModel().WithSize(80, 20).
		Ingest([]domain.RateLimitSnapshot{{
			Category:  "management",
			Remaining: 60,
			Limit:     600,
			Observed:  now,
		}}, now)

	got := m.View()
	assert.Contains(t, got, "management")
	assert.Contains(t, got, "540 / 600")
	assert.Contains(t, got, " 90%")
}

func Test_Model_Ingest_SparklineTracksHistory(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 7, 5, 12, 0, 0, 0, time.UTC)
	m := ratelimitgauge.NewModel().WithSize(80, 20)

	// Three consecutive seconds, rising utilisation. The sparkline
	// should render 3 non-space glyphs on the right-hand tail.
	m = m.Ingest([]domain.RateLimitSnapshot{{
		Category: "logs", Remaining: 100, Limit: 120, Observed: start,
	}}, start)
	m = m.Ingest([]domain.RateLimitSnapshot{{
		Category: "logs", Remaining: 60, Limit: 120, Observed: start.Add(time.Second),
	}}, start.Add(time.Second))
	m = m.Ingest([]domain.RateLimitSnapshot{{
		Category: "logs", Remaining: 12, Limit: 120, Observed: start.Add(2 * time.Second),
	}}, start.Add(2*time.Second))

	got := m.View()
	// The last three sparkline cells (right side) must all be
	// non-blank block glyphs. Count them.
	lines := strings.Split(got, "\n")
	require.GreaterOrEqual(t, len(lines), 3)
	spark := lines[2]
	// spark line prefixed by "  "; trim.
	trimmed := strings.TrimPrefix(spark, "  ")
	require.NotEmpty(t, trimmed)
	tail := []rune(trimmed)
	require.GreaterOrEqual(t, len(tail), 3)
	last3 := tail[len(tail)-3:]
	for _, r := range last3 {
		assert.NotEqual(t, ' ', r,
			"sparkline tail cells must be non-blank after 3 consecutive samples: got %q", string(last3))
	}
}

func Test_Model_Ingest_IgnoresZeroLimit(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 7, 5, 12, 0, 0, 0, time.UTC)
	m := ratelimitgauge.NewModel().WithSize(80, 20).
		Ingest([]domain.RateLimitSnapshot{{
			Category: "other", Remaining: 0, Limit: 0, Observed: now,
		}}, now)

	got := m.View()
	assert.Contains(t, got, "no rate-limit data yet",
		"snapshots with Limit=0 (no rate-limit header) must be ignored")
}

func Test_Model_AdvanceTo_DecaysOldSamples(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 7, 5, 12, 0, 0, 0, time.UTC)
	m := ratelimitgauge.NewModel().WithSize(80, 20)

	m = m.Ingest([]domain.RateLimitSnapshot{{
		Category: "management", Remaining: 300, Limit: 600, Observed: start,
	}}, start)

	// Advance well past the ring size; the sample must slide off
	// the tail and the sparkline should be all-blank.
	m = m.AdvanceTo(start.Add(2 * ratelimitgauge.HistorySeconds * time.Second))

	got := m.View()
	lines := strings.Split(got, "\n")
	require.GreaterOrEqual(t, len(lines), 3)
	spark := strings.TrimPrefix(lines[2], "  ")
	for _, r := range spark {
		assert.Equal(t, ' ', r,
			"sparkline cells must decay to blank once samples age past HistorySeconds: got %q", spark)
	}
}

func Test_Model_View_CollapsesSparklineWhenHeightTight(t *testing.T) {
	t.Parallel()
	// Height 8 with 3 categories: 3 categories × 3 rows + 2 blanks =
	// 11 rows > 8, so the gauge must drop the sparkline row and
	// render 2 rows per category (header + gauge) + separators —
	// 3*2 + 2 = 8 rows, which fits without triggering truncation.
	now := time.Date(2026, 7, 5, 12, 0, 0, 0, time.UTC)
	m := ratelimitgauge.NewModel().WithSize(80, 8).Ingest([]domain.RateLimitSnapshot{
		{Category: "management", Remaining: 100, Limit: 600, Observed: now},
		{Category: "logs", Remaining: 20, Limit: 120, Observed: now},
		{Category: "other", Remaining: 300, Limit: 500, Observed: now},
	}, now)

	got := m.View()
	// A trimmed sparkline body has exactly 2 non-empty lines per
	// category (header + gauge) — no third "  ▁▂▃…" row.
	// Count how many gauge bar lines we see; must equal 3.
	assert.Equal(t, 3, strings.Count(got, "["),
		"expected 3 gauge bars, one per category: %s", got)
	assert.Equal(t, 3, strings.Count(got, "]"),
		"expected 3 gauge bar closers: %s", got)
	// No sparkline row means no rune-block glyph on its own row.
	// A quick heuristic: the number of non-empty lines equals 3
	// categories × 2 rows = 6 rows (headers+gauges), plus 2 blank
	// separators.
	lines := strings.Split(got, "\n")
	nonEmpty := 0
	for _, l := range lines {
		if strings.TrimSpace(l) != "" {
			nonEmpty++
		}
	}
	assert.Equal(t, 6, nonEmpty,
		"tight height must collapse to 2 rows/category (header+gauge): got %d non-empty rows in %q",
		nonEmpty, got)
}

func Test_Model_View_TruncatesCategoriesToBudget(t *testing.T) {
	t.Parallel()
	// Simulate 20 categories on a 24-row terminal. Even after the
	// sparkline collapses to 2 rows/category, 20*2 + 19 = 59 lines
	// exceeds any modal budget. The gauge must slice down to the
	// worst-used top-N so the body never overflows.
	now := time.Date(2026, 7, 5, 12, 0, 0, 0, time.UTC)
	snaps := make([]domain.RateLimitSnapshot, 20)
	for i := range snaps {
		snaps[i] = domain.RateLimitSnapshot{
			Category:  fmt.Sprintf("cat%02d", i),
			Remaining: 1000 - 10*i, // increasing used% as i grows
			Limit:     1000,
			Observed:  now,
		}
	}
	// bodyHeight-4 for a 24-row terminal maps to ~15 body rows in
	// the app shell. Use 15 here.
	m := ratelimitgauge.NewModel().WithSize(80, 15).Ingest(snaps, now)

	got := m.View()
	lines := strings.Split(got, "\n")
	// Sanity: overall body must fit within the height budget.
	assert.LessOrEqual(t, len(lines), 15,
		"gauge body must not exceed the supplied height budget: got %d lines", len(lines))
	// Under budget=15 with perRow=2 (spark collapsed),
	// maxCategories = (15+1)/(2+1) = 5. Expect exactly 5 gauge bars.
	assert.Equal(t, 5, strings.Count(got, "["),
		"expected 5 gauge bars after truncation: %s", got)
}

func Test_Model_View_SortsWorstFirst(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 7, 5, 12, 0, 0, 0, time.UTC)
	m := ratelimitgauge.NewModel().WithSize(80, 30).Ingest([]domain.RateLimitSnapshot{
		{Category: "other", Remaining: 400, Limit: 500, Observed: now},        // 20% used
		{Category: "logs", Remaining: 10, Limit: 120, Observed: now},          // ~92% used
		{Category: "management", Remaining: 120, Limit: 600, Observed: now},   // 80% used
	}, now)

	got := m.View()
	idxLogs := strings.Index(got, "logs")
	idxMgmt := strings.Index(got, "management")
	idxOther := strings.Index(got, "other")
	require.GreaterOrEqual(t, idxLogs, 0)
	require.GreaterOrEqual(t, idxMgmt, 0)
	require.GreaterOrEqual(t, idxOther, 0)
	assert.Less(t, idxLogs, idxMgmt, "highest used% category must render first")
	assert.Less(t, idxMgmt, idxOther, "categories must sort by used% desc")
}
