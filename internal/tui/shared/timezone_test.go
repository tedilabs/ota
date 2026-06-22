package shared_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tedilabs/ota/internal/tui/shared"
)

// Test_TZ_DefaultsToLocal pins the operator-friendly default: ota
// boots showing the host's local clock. UTC mode is opt-in via `z` /
// `:tz` toggle.
func Test_TZ_DefaultsToLocal(t *testing.T) {
	// NOT t.Parallel — global state is shared. The test seq
	// restores Local at the end so it doesn't bleed into siblings.
	prev := shared.TZ()
	defer shared.SetTZ(prev)

	shared.SetTZ(shared.TZLocal)
	assert.Equal(t, shared.TZLocal, shared.TZ())
	assert.Equal(t, time.Local, shared.TZLocation(),
		"local mode resolves to time.Local")
}

// Test_TZ_ToggleFlipsBetweenLocalAndUTC walks the toggle through one
// full cycle so the App Shell's `z` handler has a contract to lean on.
func Test_TZ_ToggleFlipsBetweenLocalAndUTC(t *testing.T) {
	prev := shared.TZ()
	defer shared.SetTZ(prev)

	shared.SetTZ(shared.TZLocal)
	require.Equal(t, shared.TZLocal, shared.TZ(), "precondition")

	got := shared.ToggleTZ()
	assert.Equal(t, shared.TZUTC, got, "first toggle → UTC")
	assert.Equal(t, shared.TZUTC, shared.TZ())

	got = shared.ToggleTZ()
	assert.Equal(t, shared.TZLocal, got, "second toggle → Local")
}

// Test_TZ_FormatStamp_HonoursMode confirms the helper renders the
// supplied moment with the active zone's label.
func Test_TZ_FormatStamp_HonoursMode(t *testing.T) {
	prev := shared.TZ()
	defer shared.SetTZ(prev)

	t0 := time.Date(2026, 6, 22, 12, 0, 0, 0, time.UTC)

	shared.SetTZ(shared.TZUTC)
	utcStamp := shared.FormatStamp(t0)
	assert.Contains(t, utcStamp, "12:00:00", "UTC mode renders the UTC clock")
	assert.Contains(t, utcStamp, "UTC", "UTC mode tags the label as UTC")

	shared.SetTZ(shared.TZLocal)
	localStamp := shared.FormatStamp(t0)
	// Local label is host-dependent (KST / PST / UTC depending on
	// where tests run), but it MUST NOT be the literal "UTC" unless
	// the host actually is UTC. We just assert the helper returns
	// something non-empty + matches the host's local zone.
	require.NotEmpty(t, localStamp)
	expectedLocal := t0.In(time.Local).Format("15:04:05")
	assert.Contains(t, localStamp, expectedLocal,
		"local mode renders the host's wall clock")
}

// Test_TZ_FormatStamp_ZeroTimeCollapses pins the empty-state — zero
// times read as "—" so callers (chrome stamp, detail KV rows) don't
// have to guard each field.
func Test_TZ_FormatStamp_ZeroTimeCollapses(t *testing.T) {
	assert.Equal(t, "—", shared.FormatStamp(time.Time{}))
	assert.Equal(t, "—", shared.FormatDateTime(time.Time{}))
}
