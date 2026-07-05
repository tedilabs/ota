package testfx

import (
	"os"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/tedilabs/ota/internal/tui/shared"
)

// PinTestEnvironment fixes the rendering profile so golden output is
// deterministic across machines:
//
//   - NO_COLOR=1 propagates to any code that branches on shared.MonochromeEnabled.
//   - lipgloss.SetColorProfile(termenv.Ascii) forces every Style.Render to skip
//     color sequences entirely (defense-in-depth even when StripANSI runs).
//   - shared.SetTZ(TZUTC) pins the timezone toggle to UTC so timestamp
//     goldens render the same shape regardless of the host's TZ — the
//     `z` toggle's user-facing default stays Local; only tests force
//     UTC.
//
// Call once from an init() at the top of each *_golden_test.go.
func PinTestEnvironment() {
	_ = os.Setenv("NO_COLOR", "1")
	// shared.MonochromeEnabled() caches NO_COLOR at package init; the
	// shared package initialises before this init() runs, so refresh
	// the cache to observe the value we just set.
	shared.RefreshMonochromeEnabledForTest()
	lipgloss.SetColorProfile(termenv.Ascii)
	shared.SetTZ(shared.TZUTC)
}
