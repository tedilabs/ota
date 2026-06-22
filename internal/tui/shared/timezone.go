package shared

// Timezone toggle — operators flip the rendering between the host's
// local timezone and UTC with the `z` key. Default = local so the
// chrome's "updated …" stamp + Logs timestamps land in the operator's
// natural reading frame at boot; UTC mode helps when cross-checking
// against Okta support tickets / dashboards that always quote UTC.
//
// Global package-level state mirrors the existing PII-mask toggle
// pattern: any screen that renders a timestamp reads TZLocation() /
// TZLabel() at View time, so the toggle takes effect on the very
// next render with no model wiring required.

import (
	"sync"
	"time"
)

// TZMode classifies which clock the operator is reading. Two values
// — adding more (UTC offset variants, named zones from a config)
// would mean replacing the package-level toggle with a richer
// selector; keeping the surface minimal for now.
type TZMode int

const (
	// TZLocal is the host's local zone (time.Local). Default.
	TZLocal TZMode = iota
	// TZUTC is the UTC zone.
	TZUTC
)

// String returns the human-readable mode tag. Used by toast text
// when the operator toggles ("Timezone: UTC" / "Timezone: Local").
func (m TZMode) String() string {
	if m == TZUTC {
		return "UTC"
	}
	return "Local"
}

var (
	tzMu   sync.RWMutex
	tzMode = TZLocal
)

// TZ returns the current timezone mode.
func TZ() TZMode {
	tzMu.RLock()
	defer tzMu.RUnlock()
	return tzMode
}

// SetTZ overrides the current mode. Mirrors how the toggle handler
// uses ToggleTZ() — exposed for tests + future palette `:tz local /
// :tz utc` aliases.
func SetTZ(m TZMode) {
	tzMu.Lock()
	tzMode = m
	tzMu.Unlock()
}

// ToggleTZ flips between Local and UTC, returning the new mode so
// the caller can render a toast immediately.
func ToggleTZ() TZMode {
	tzMu.Lock()
	defer tzMu.Unlock()
	if tzMode == TZLocal {
		tzMode = TZUTC
	} else {
		tzMode = TZLocal
	}
	return tzMode
}

// TZLocation returns the *time.Location the active mode resolves to.
// Callers feed it to t.In() before formatting.
func TZLocation() *time.Location {
	if TZ() == TZUTC {
		return time.UTC
	}
	return time.Local
}

// TZLabel returns the short label rendered next to timestamps and on
// the chrome's title bar. UTC mode always reads "UTC"; local mode
// reads the zone abbreviation (e.g. "KST", "PST") at the current
// instant — DST handled by Go's time package transparently.
func TZLabel() string {
	if TZ() == TZUTC {
		return "UTC"
	}
	name, _ := time.Now().Zone()
	if name == "" {
		return "Local"
	}
	return name
}

// FormatTimestamp renders t in the current timezone using layout.
// The standard Go layout reference string ("2006-01-02 15:04:05")
// applies unchanged.
func FormatTimestamp(t time.Time, layout string) string {
	if t.IsZero() {
		return "—"
	}
	return t.In(TZLocation()).Format(layout)
}

// FormatStamp returns "15:04:05 TZ" — the shape the chrome's
// "updated …" segment uses. Zero times collapse to "—" so callers
// can pass freshly-zeroed snapshots without guarding.
func FormatStamp(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	return t.In(TZLocation()).Format("15:04:05") + " " + TZLabel()
}

// FormatDateTime renders the canonical "2006-01-02 15:04:05 TZ"
// stamp shared screens use in detail KVs. Zero times collapse to
// "—" so callers don't have to guard each field.
func FormatDateTime(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	return t.In(TZLocation()).Format("2006-01-02 15:04:05") + " " + TZLabel()
}
