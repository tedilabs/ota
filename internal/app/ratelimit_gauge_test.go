package app_test

// MW-11 — `:ratelimit` opens a real-time gauge overlay backed by
// ratelimitgauge.Model. The palette route + a per-second tea.Tick
// keep the sparkline scrolling while the app makes calls.

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tedilabs/ota/internal/app"
	"github.com/tedilabs/ota/internal/domain"
)

// openRateLimitOverlay drives the `:ratelimit` palette path and
// returns the App Shell with the gauge modal open.
func openRateLimitOverlay(t *testing.T, m app.Model) app.Model {
	t.Helper()

	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(":")})
	model := updated.(app.Model)
	if cmd != nil {
		if msg := cmd(); msg != nil {
			updated, _ = model.Update(msg)
			model = updated.(app.Model)
		}
	}
	for _, r := range "ratelimit" {
		updated, _ = model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		model = updated.(app.Model)
	}
	updated, cmd = model.Update(tea.KeyMsg{Type: tea.KeyEnter})
	model = updated.(app.Model)
	require.NotNil(t, cmd, "Enter must produce a Cmd for :ratelimit")
	msg := cmd()
	require.NotNil(t, msg, "openRateLimitCmd must produce a msg")
	updated, _ = model.Update(msg)
	return updated.(app.Model)
}

// Test_Palette_RateLimit_OpensGaugeOverlay drives `:ratelimit` through
// the palette and asserts the resulting Overlay is the gauge modal.
func Test_Palette_RateLimit_OpensGaugeOverlay(t *testing.T) {
	t.Parallel()

	port := stubRateLimitPort{snaps: []domain.RateLimitSnapshot{{
		Category:  "management",
		Remaining: 60,
		Limit:     600,
	}}}
	m := app.New(app.Deps{InitialScreen: app.ScreenUsers, RateLimit: port})
	model := openRateLimitOverlay(t, m)

	assert.Equal(t, app.OverlayRateLimit, model.Overlay(),
		":ratelimit palette command must open OverlayRateLimit")

	view := model.View()
	assert.Contains(t, view, "management",
		"gauge modal must render the category name from the RateLimitPort")
	assert.Contains(t, view, "540 / 600",
		"gauge modal must render used/limit numbers from the snapshot")
}

// Test_RateLimitGauge_EscClosesOverlay locks in the standard overlay
// close gesture.
func Test_RateLimitGauge_EscClosesOverlay(t *testing.T) {
	t.Parallel()

	m := app.New(app.Deps{InitialScreen: app.ScreenUsers})
	model := openRateLimitOverlay(t, m)
	require.Equal(t, app.OverlayRateLimit, model.Overlay(),
		"precondition: overlay is open before Esc")

	updated, _ := model.Update(tea.KeyMsg{Type: tea.KeyEsc})
	assert.Equal(t, app.OverlayNone, updated.(app.Model).Overlay(),
		"Esc must close the ratelimit gauge overlay")
}
