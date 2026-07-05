package shared

import (
	"embed"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/charmbracelet/lipgloss"
	"gopkg.in/yaml.v3"
)

// MW-10 — theme theme system. A ThemeDef is the on-disk (YAML) form of
// a Tokens palette. Three built-ins ship embedded (dark, light,
// high-contrast); operators can drop custom themes into
// ~/.config/ota/themes/<name>.yaml and select them via `--theme <name>`
// or `:theme <name>`.

//go:embed themes/*.yaml
var builtinSkinsFS embed.FS

// ThemeTone is one Tokens field's serialised form — foreground / background
// colour plus a handful of SGR attributes. Every field is optional so a
// theme can express fg-only, bg-only, or attribute-only tones.
type ThemeTone struct {
	FG        string `yaml:"fg,omitempty"`
	BG        string `yaml:"bg,omitempty"`
	Bold      bool   `yaml:"bold,omitempty"`
	Faint     bool   `yaml:"faint,omitempty"`
	Underline bool   `yaml:"underline,omitempty"`
	Reverse   bool   `yaml:"reverse,omitempty"`
	Italic    bool   `yaml:"italic,omitempty"`
}

// ThemeDef is the YAML shape of a theme: a name plus one tone per Tokens
// field, keyed by the snake_case field name (see toneKeys below).
type ThemeDef struct {
	Name  string              `yaml:"name"`
	Tones map[string]ThemeTone `yaml:"tones"`
}

// Style materialises this tone into a lipgloss.Style.
func (t ThemeTone) Style() lipgloss.Style {
	s := lipgloss.NewStyle()
	if t.FG != "" {
		s = s.Foreground(lipgloss.Color(t.FG))
	}
	if t.BG != "" {
		s = s.Background(lipgloss.Color(t.BG))
	}
	if t.Bold {
		s = s.Bold(true)
	}
	if t.Faint {
		s = s.Faint(true)
	}
	if t.Underline {
		s = s.Underline(true)
	}
	if t.Reverse {
		s = s.Reverse(true)
	}
	if t.Italic {
		s = s.Italic(true)
	}
	return s
}

// Tokens converts the ThemeDef into a fully-populated Tokens set. Missing
// tones fall back to plain (unstyled) so partial themes render legibly.
func (d ThemeDef) Tokens() Tokens {
	tone := func(k string) lipgloss.Style { return d.Tones[k].Style() }
	return Tokens{
		BG:          tone("bg"),
		FG:          tone("fg"),
		Muted:       tone("muted"),
		Header:      tone("header"),
		Accent:      tone("accent"),
		Primary:     tone("primary"),
		Success:     tone("success"),
		Warning:     tone("warning"),
		Danger:      tone("danger"),
		Info:        tone("info"),
		Magenta:     tone("magenta"),
		BadgeSys:    tone("badge_sys"),
		BadgeRule:   tone("badge_rule"),
		BadgeLarge:  tone("badge_large"),
		BadgeUnmask: tone("badge_unmask"),
		RowCursor:   tone("row_cursor"),
		RowDanger:   tone("row_danger"),
		RowWarning:  tone("row_warning"),
		RowMuted:    tone("row_muted"),
		RowChanged:  tone("row_changed"),
	}
}

// builtinSkins is the fixed name → embedded-file map. Filenames on disk
// use underscores so YAML anchors read naturally; the lookup name is
// hyphenated to match ThemeName / CLI convention.
var builtinSkins = map[string]string{
	"dark":          "themes/dark.yaml",
	"light":         "themes/light.yaml",
	"high-contrast": "themes/high_contrast.yaml",
}

// BuiltinSkinNames returns the embedded theme names in a stable order —
// used by palette autocomplete and by tests iterating every builtin.
func BuiltinSkinNames() []string { return []string{"dark", "light", "high-contrast"} }

// LoadTheme resolves a theme name to its Tokens. Search order:
//  1. Embedded themes (dark / light / high-contrast).
//  2. ~/.config/ota/themes/<name>.yaml on disk.
//
// Returns an error when neither source has the name — callers should
// surface a toast so the operator sees why nothing changed.
func LoadTheme(name string) (Tokens, error) {
	def, err := LoadSkinDef(name)
	if err != nil {
		return Tokens{}, err
	}
	return def.Tokens(), nil
}

// LoadSkinDef is LoadTheme's structural counterpart — returns the raw
// ThemeDef so callers (tests, YAML round-trip) can inspect it before
// materialising Tokens.
func LoadSkinDef(name string) (ThemeDef, error) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return ThemeDef{}, fmt.Errorf("theme name is empty")
	}
	if path, ok := builtinSkins[trimmed]; ok {
		data, err := builtinSkinsFS.ReadFile(path)
		if err != nil {
			return ThemeDef{}, fmt.Errorf("theme %q: %w", trimmed, err)
		}
		return parseSkinDef(data, trimmed)
	}
	path, err := userSkinPath(trimmed)
	if err != nil {
		return ThemeDef{}, fmt.Errorf("theme %q: %w", trimmed, err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return ThemeDef{}, fmt.Errorf("theme %q not found (looked in embedded themes and %s)", trimmed, path)
		}
		return ThemeDef{}, fmt.Errorf("theme %q: %w", trimmed, err)
	}
	return parseSkinDef(data, trimmed)
}

func parseSkinDef(data []byte, want string) (ThemeDef, error) {
	var def ThemeDef
	if err := yaml.Unmarshal(data, &def); err != nil {
		return ThemeDef{}, fmt.Errorf("theme %q: parse: %w", want, err)
	}
	if def.Name == "" {
		def.Name = want
	}
	return def, nil
}

// userSkinPath maps a theme name to its expected filesystem location.
// Honours XDG_CONFIG_HOME then falls back to $HOME/.config/ota/themes.
func userSkinPath(name string) (string, error) {
	base := os.Getenv("XDG_CONFIG_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		base = filepath.Join(home, ".config")
	}
	return filepath.Join(base, "ota", "themes", name+".yaml"), nil
}

// --- Active theme state ---------------------------------------------------
//
// Screens read the live Tokens via ActiveTokens() every View() so a
// runtime theme swap (`:theme light`) reflects on the next frame. The
// state is mutable-under-mutex so goroutines racing on Update / View
// stay safe.
var (
	activeMu     sync.RWMutex
	activeTokens Tokens
	activeName   = "dark"
)

func init() {
	if tk, err := LoadTheme("dark"); err == nil {
		activeTokens = tk
	} else {
		// Fallback to the compiled-in Dark() so the app is never left
		// with a zero-value Tokens if embed misbehaves.
		activeTokens = Dark()
	}
}

// SetActiveTheme loads name and — on success — makes it the active
// Tokens for subsequent ActiveTokens() calls. Returns the loaded
// Tokens plus any error so callers can surface a toast on failure
// without mutating state.
func SetActiveTheme(name string) (Tokens, error) {
	tk, err := LoadTheme(name)
	if err != nil {
		return Tokens{}, err
	}
	activeMu.Lock()
	activeTokens = tk
	activeName = strings.TrimSpace(name)
	activeMu.Unlock()
	return tk, nil
}

// ActiveTokens returns the live Tokens. NO_COLOR wins — the palette
// swap is a no-op under monochrome (Lipgloss strips SGR anyway, but
// keeping Monochrome() explicit means the Row* attribute fallbacks
// still apply).
func ActiveTokens() Tokens {
	if MonochromeEnabled() {
		return Monochrome()
	}
	activeMu.RLock()
	defer activeMu.RUnlock()
	return activeTokens
}

// ActiveSkinName reports the currently-loaded theme identifier.
func ActiveSkinName() string {
	activeMu.RLock()
	defer activeMu.RUnlock()
	return activeName
}
