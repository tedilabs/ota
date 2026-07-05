// Package ratelimitgauge renders the `:ratelimit` overlay — a real-time
// gauge + 60-second sparkline per Okta rate-limit category. The App
// Shell feeds RateLimitSnapshot samples in via Ingest on each tea.Tick;
// the model owns a per-category ring buffer of used% samples so
// operators can watch consumption trend while the app makes calls.
package ratelimitgauge

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/tedilabs/ota/internal/domain"
)

// HistorySeconds is the ring-buffer depth — one bucket per second, so
// the sparkline spans the last 60 seconds of observation.
const HistorySeconds = 60

// sparkGlyphs maps a normalized 0..1 used% to a Unicode block glyph.
// Index 0 is "empty / no data"; the last index is "full".
var sparkGlyphs = []rune{' ', '▁', '▂', '▃', '▄', '▅', '▆', '▇', '█'}

// bucket is one second's worth of observation. Empty buckets have
// filled == false and render as a space.
type bucket struct {
	pct    float64 // used / limit, 0..1
	filled bool
}

// history tracks one category's rolling per-second used% samples.
// buckets[0] is the current second; ringing is implicit — Ingest
// shifts entries when the observation clock advances.
type history struct {
	last    domain.RateLimitSnapshot
	buckets [HistorySeconds]bucket
	// anchor is the wall-clock time buckets[0] refers to. Ingest
	// advances anchor and shifts buckets right when the sample's
	// Observed second is newer.
	anchor time.Time
}

// Model owns the per-category histories rendered by :ratelimit.
// Value-receiver semantics match Bubble Tea's tea.Model contract.
type Model struct {
	histories map[string]*history
	width     int
	height    int
}

// NewModel returns an empty gauge. Ingest populates it.
func NewModel() Model {
	return Model{histories: map[string]*history{}}
}

// WithSize sizes the modal body. The App Shell pipes the chrome
// content rectangle in per WindowSizeMsg so the sparkline stretches
// to fit and the top-N collapse rule (height budget) fires.
func (m Model) WithSize(w, h int) Model {
	m.width = w
	m.height = h
	return m
}

// Ingest merges the current Snapshots() from the RateLimitPort into
// the ring buffers. `now` is the wall-clock time of the tick — samples
// with an Observed timestamp older than now-HistorySeconds are ignored.
// Duplicate samples (same Observed second) coalesce so a monitor that
// returns the same last-known reading on every tick doesn't inflate
// history.
func (m Model) Ingest(snaps []domain.RateLimitSnapshot, now time.Time) Model {
	if m.histories == nil {
		m.histories = map[string]*history{}
	}
	for _, s := range snaps {
		if s.Category == "" || s.Limit <= 0 {
			continue
		}
		h := m.histories[s.Category]
		if h == nil {
			h = &history{anchor: bucketTime(now)}
			m.histories[s.Category] = h
		}
		h.last = s
		h.advanceTo(bucketTime(now))
		if !s.Observed.IsZero() {
			// Place the sample into the bucket matching its
			// observation second — but never in the future.
			offset := int(h.anchor.Sub(bucketTime(s.Observed)) / time.Second)
			if offset < 0 {
				offset = 0
			}
			if offset < HistorySeconds {
				pct := float64(s.Limit-s.Remaining) / float64(s.Limit)
				if pct < 0 {
					pct = 0
				}
				if pct > 1 {
					pct = 1
				}
				h.buckets[offset] = bucket{pct: pct, filled: true}
			}
		}
	}
	return m
}

// AdvanceTo ages every history's ring so idle categories still show
// empty tail buckets scrolling past. Called on tick even when no new
// snapshots arrive so the sparkline visually decays instead of freezing.
func (m Model) AdvanceTo(now time.Time) Model {
	for _, h := range m.histories {
		h.advanceTo(bucketTime(now))
	}
	return m
}

// View renders the gauge modal body. Empty state emits a placeholder
// so the operator knows the overlay is live but the transport hasn't
// spoken yet.
func (m Model) View() string {
	if len(m.histories) == 0 {
		return "no rate-limit data yet"
	}

	names := sortedCategories(m.histories)
	// Height budget: each category renders as 3 lines (header,
	// gauge, sparkline) + 1 blank separator. When the budget is
	// tight (80x24 collapses to ~15 body rows) drop the sparkline
	// row so the top-N categories still fit; if the collapsed form
	// still doesn't fit, truncate to the worst-used top categories
	// so the body never overflows the modal.
	includeSpark := true
	if m.height > 0 {
		perRow := 3 // header + gauge + spark
		budget := m.height
		if len(names)*perRow+len(names)-1 > budget {
			includeSpark = false
			perRow = 2 // header + gauge
		}
		// Rows consumed by N categories = N*perRow + (N-1) separators
		// = N*(perRow+1) - 1. Solve N*(perRow+1) - 1 <= budget for N.
		maxCategories := (budget + 1) / (perRow + 1)
		if maxCategories < 1 {
			maxCategories = 1
		}
		if len(names) > maxCategories {
			names = names[:maxCategories]
		}
	}

	sparkWidth := m.sparkWidth()
	gaugeWidth := m.gaugeBarWidth()

	var b strings.Builder
	for i, name := range names {
		h := m.histories[name]
		last := h.last
		used := last.Limit - last.Remaining
		if used < 0 {
			used = 0
		}
		pct := 0.0
		if last.Limit > 0 {
			pct = float64(used) / float64(last.Limit)
		}
		header := fmt.Sprintf("%-12s %5d / %-5d  %3d%%",
			name, used, last.Limit, int(pct*100+0.5))
		b.WriteString(header)
		b.WriteByte('\n')
		b.WriteString("  ")
		b.WriteString(renderGauge(pct, gaugeWidth))
		b.WriteByte('\n')
		if includeSpark {
			b.WriteString("  ")
			b.WriteString(renderSpark(h.buckets[:], sparkWidth))
			b.WriteByte('\n')
		}
		if i < len(names)-1 {
			b.WriteByte('\n')
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

func (m Model) sparkWidth() int {
	// Sparkline caps at HistorySeconds so 1 bucket == 1 cell; when
	// the modal is narrow (say 40 cells inner) it gracefully shrinks.
	w := HistorySeconds
	if m.width > 0 && m.width-4 < w {
		w = m.width - 4
	}
	if w < 8 {
		w = 8
	}
	return w
}

func (m Model) gaugeBarWidth() int {
	w := 40
	if m.width > 0 && m.width-4 < w {
		w = m.width - 4
	}
	if w < 10 {
		w = 10
	}
	return w
}

// renderGauge draws a proportional bar `[███████·······] ` for the
// supplied used% ratio. Kept token-neutral so callers wrap the box in
// their theme's Muted/Warning/Danger as appropriate.
func renderGauge(pct float64, width int) string {
	if width < 3 {
		width = 3
	}
	inner := width - 2
	fill := int(pct*float64(inner) + 0.5)
	if fill < 0 {
		fill = 0
	}
	if fill > inner {
		fill = inner
	}
	var b strings.Builder
	b.WriteByte('[')
	for i := 0; i < inner; i++ {
		if i < fill {
			b.WriteRune('█')
		} else {
			b.WriteRune('·')
		}
	}
	b.WriteByte(']')
	return b.String()
}

// renderSpark maps the last `width` buckets (most recent on the right)
// into sparkline glyphs. Empty buckets render as spaces so decay is
// visible.
func renderSpark(buckets []bucket, width int) string {
	if width > len(buckets) {
		width = len(buckets)
	}
	var b strings.Builder
	// buckets[0] is "now"; render oldest → newest so time reads
	// left-to-right.
	for i := width - 1; i >= 0; i-- {
		bk := buckets[i]
		if !bk.filled {
			b.WriteRune(sparkGlyphs[0])
			continue
		}
		idx := int(bk.pct*float64(len(sparkGlyphs)-1) + 0.5)
		if idx < 1 {
			idx = 1
		}
		if idx > len(sparkGlyphs)-1 {
			idx = len(sparkGlyphs) - 1
		}
		b.WriteRune(sparkGlyphs[idx])
	}
	return b.String()
}

// advanceTo shifts the ring so buckets[0] refers to `t`. Elapsed
// seconds get overwritten with empty buckets, older data slides right
// and drops off the tail.
func (h *history) advanceTo(t time.Time) {
	if h.anchor.IsZero() {
		h.anchor = t
		return
	}
	if !t.After(h.anchor) {
		return
	}
	elapsed := int(t.Sub(h.anchor) / time.Second)
	if elapsed <= 0 {
		return
	}
	if elapsed >= HistorySeconds {
		h.buckets = [HistorySeconds]bucket{}
		h.anchor = t
		return
	}
	// Shift right by `elapsed`; head slots become empty.
	for i := HistorySeconds - 1; i >= elapsed; i-- {
		h.buckets[i] = h.buckets[i-elapsed]
	}
	for i := 0; i < elapsed; i++ {
		h.buckets[i] = bucket{}
	}
	h.anchor = t
}

// bucketTime truncates to the second so ticks / observations align.
func bucketTime(t time.Time) time.Time {
	return t.Truncate(time.Second)
}

// sortedCategories returns histories keys in a deterministic display
// order — worst-used first, ties broken alphabetically — so the top
// of the modal always spotlights the category closest to depletion.
func sortedCategories(hs map[string]*history) []string {
	names := make([]string, 0, len(hs))
	for k := range hs {
		names = append(names, k)
	}
	sort.Slice(names, func(i, j int) bool {
		hi, hj := hs[names[i]], hs[names[j]]
		pi := usedPct(hi.last)
		pj := usedPct(hj.last)
		if pi != pj {
			return pi > pj
		}
		return names[i] < names[j]
	})
	return names
}

func usedPct(s domain.RateLimitSnapshot) float64 {
	if s.Limit <= 0 {
		return 0
	}
	used := s.Limit - s.Remaining
	if used < 0 {
		used = 0
	}
	pct := float64(used) / float64(s.Limit)
	if pct > 1 {
		pct = 1
	}
	return pct
}
