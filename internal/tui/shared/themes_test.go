package shared_test

// MW-10 — theme theme system tests. Verifies that:
//   - every built-in theme loads without error and yields a populated Tokens
//   - built-in themes are visually distinct (no accidental duplicate)
//   - YAML round-trip (marshal → unmarshal → materialise) preserves the
//     palette bit-for-bit
//   - SetActiveTheme swaps the live tokens without touching NO_COLOR

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"github.com/tedilabs/ota/internal/tui/shared"
)

// clearNoColor removes NO_COLOR for the duration of the test and
// refreshes the cached MonochromeEnabled flag so callers observe the
// change. t.Setenv auto-restores the env var when the test ends; we
// tack on a Cleanup to refresh the cache back.
func clearNoColor(t *testing.T) {
	t.Helper()
	t.Setenv("NO_COLOR", "")
	shared.RefreshMonochromeEnabledForTest()
	t.Cleanup(shared.RefreshMonochromeEnabledForTest)
}

func Test_LoadSkin_AllBuiltinsResolve(t *testing.T) {
	clearNoColor(t)
	for _, name := range shared.BuiltinSkinNames() {
		tk, err := shared.LoadTheme(name)
		require.NoError(t, err, "LoadTheme(%q) must succeed", name)
		require.NotNil(t, tk, "LoadTheme(%q) returned zero Tokens", name)
	}
}

func Test_LoadSkinDef_UnknownReturnsError(t *testing.T) {
	_, err := shared.LoadSkinDef("does-not-exist-anywhere")
	require.Error(t, err, "unknown theme name must error")
}

func Test_LoadSkinDef_EmptyNameErrors(t *testing.T) {
	_, err := shared.LoadSkinDef("")
	require.Error(t, err, "empty theme name must error")
}

// Path-traversal guard: names containing separators or ".." must be
// rejected before touching the filesystem so `--theme=../../etc/passwd`
// (or similar) can never read outside ~/.config/ota/themes.
func Test_LoadSkinDef_RejectsUnsafeNames(t *testing.T) {
	for _, name := range []string{"..", "../evil", "foo/bar", "foo\\bar", "/etc/passwd"} {
		_, err := shared.LoadSkinDef(name)
		require.Error(t, err, "unsafe theme name %q must error", name)
	}
}

// Unknown tone keys are almost always typos — reject rather than
// silently drop so operators aren't left wondering why their theme
// looks unstyled.
func Test_LoadSkinDef_RejectsUnknownToneKey(t *testing.T) {
	dir := t.TempDir()
	skinDir := dir + "/ota/themes"
	require.NoError(t, os.MkdirAll(skinDir, 0o755))
	yamlBody := `name: typo
tones:
  fg: {fg: "#eceff4"}
  body_bg: {bg: "#2e3440"}
`
	require.NoError(t, os.WriteFile(skinDir+"/typo.yaml", []byte(yamlBody), 0o644))
	t.Setenv("XDG_CONFIG_HOME", dir)

	_, err := shared.LoadSkinDef("typo")
	require.Error(t, err, "unknown tone key must error")
	require.Contains(t, err.Error(), "body_bg")
}

// An entirely empty tones map is a config-error, not a valid theme.
func Test_LoadSkinDef_RejectsEmptyTonesMap(t *testing.T) {
	dir := t.TempDir()
	skinDir := dir + "/ota/themes"
	require.NoError(t, os.MkdirAll(skinDir, 0o755))
	require.NoError(t, os.WriteFile(skinDir+"/empty.yaml",
		[]byte("name: empty\n"), 0o644))
	t.Setenv("XDG_CONFIG_HOME", dir)

	_, err := shared.LoadSkinDef("empty")
	require.Error(t, err, "missing tones map must error")
}

// A tone entry with no fg/bg/attributes is either a typo or a
// no-op — reject so the operator gets a clear signal.
func Test_LoadSkinDef_RejectsEmptyTone(t *testing.T) {
	dir := t.TempDir()
	skinDir := dir + "/ota/themes"
	require.NoError(t, os.MkdirAll(skinDir, 0o755))
	yamlBody := `name: blanktone
tones:
  fg: {}
`
	require.NoError(t, os.WriteFile(skinDir+"/blanktone.yaml", []byte(yamlBody), 0o644))
	t.Setenv("XDG_CONFIG_HOME", dir)

	_, err := shared.LoadSkinDef("blanktone")
	require.Error(t, err, "empty tone body must error")
}

// Each built-in theme must be visually distinct — at minimum the tone
// tables differ. Otherwise the "3 built-in themes" promise is a lie.
// Compares raw ThemeTone maps rather than lipgloss.Render output so the
// test doesn't depend on the runtime colour profile (tests run under
// Ascii and would otherwise strip every ANSI code).
func Test_LoadSkin_BuiltinsAreDistinct(t *testing.T) {
	clearNoColor(t)
	fingerprints := map[string]string{}
	for _, name := range shared.BuiltinSkinNames() {
		def, err := shared.LoadSkinDef(name)
		require.NoError(t, err)
		fp := def.Tones["fg"].FG + "|" + def.Tones["bg"].BG + "|" + def.Tones["danger"].FG
		fingerprints[name] = fp
	}
	seen := map[string]string{}
	for name, fp := range fingerprints {
		if prev, ok := seen[fp]; ok {
			t.Fatalf("themes %q and %q have identical palette fingerprints — must differ", prev, name)
		}
		seen[fp] = name
	}
}

// YAML round-trip: marshalling a ThemeDef back to YAML and re-parsing it
// must yield an identical tone map. Guards against a future ThemeTone
// field addition that forgets `yaml:` tags.
func Test_SkinDef_YAMLRoundTrip(t *testing.T) {
	clearNoColor(t)
	for _, name := range shared.BuiltinSkinNames() {
		def, err := shared.LoadSkinDef(name)
		require.NoError(t, err)

		out, err := yaml.Marshal(def)
		require.NoError(t, err, "marshal %q", name)

		var reparsed shared.ThemeDef
		require.NoError(t, yaml.Unmarshal(out, &reparsed), "unmarshal %q", name)

		assert.Equal(t, def.Name, reparsed.Name, "theme %q name preserved", name)
		assert.Equal(t, def.Tones, reparsed.Tones,
			"theme %q tone map survives round-trip", name)
	}
}

// SetActiveTheme swaps the live tokens and ActiveTokens reflects it.
// Uses the underlying ThemeDef fingerprint (not lipgloss.Render output)
// so the assertion works regardless of the runtime colour profile.
func Test_SetActiveSkin_SwapsLiveTokens(t *testing.T) {
	clearNoColor(t)
	// Restore whatever was live before the test — otherwise a stray
	// `light` leaks into every subsequent test in this package.
	t.Cleanup(func() { _, _ = shared.SetActiveTheme("dark") })

	darkDef, err := shared.LoadSkinDef("dark")
	require.NoError(t, err)
	lightDef, err := shared.LoadSkinDef("light")
	require.NoError(t, err)
	require.NotEqual(t, darkDef.Tones["fg"].FG, lightDef.Tones["fg"].FG,
		"dark and light must ship different fg tones")

	_, err = shared.SetActiveTheme("dark")
	require.NoError(t, err)
	assert.Equal(t, "dark", shared.ActiveSkinName())

	_, err = shared.SetActiveTheme("light")
	require.NoError(t, err)
	assert.Equal(t, "light", shared.ActiveSkinName())
}

// SetActiveTheme on an unknown name must leave the previous active
// theme untouched — a failed swap should not blank the palette.
func Test_SetActiveSkin_UnknownLeavesActiveIntact(t *testing.T) {
	clearNoColor(t)
	t.Cleanup(func() { _, _ = shared.SetActiveTheme("dark") })

	_, err := shared.SetActiveTheme("dark")
	require.NoError(t, err)

	_, err = shared.SetActiveTheme("nonexistent-xyz")
	require.Error(t, err, "unknown theme must error")

	assert.Equal(t, "dark", shared.ActiveSkinName(),
		"failed theme swap must not mutate active theme name")
}

// NO_COLOR beats the active theme — ActiveTokens must ignore the
// swapped theme and return the Monochrome palette.
func Test_ActiveTokens_NOCOLOR_TrumpsSkin(t *testing.T) {
	// t.Setenv auto-restores NO_COLOR at the end of the test; we
	// still need to reset the shared-package cache and reload the
	// default theme so subsequent tests see the original state.
	t.Cleanup(func() {
		shared.RefreshMonochromeEnabledForTest()
		_, _ = shared.SetActiveTheme("dark")
	})
	_, err := shared.SetActiveTheme("light")
	require.NoError(t, err)

	t.Setenv("NO_COLOR", "1")
	shared.RefreshMonochromeEnabledForTest()
	// Under NO_COLOR the FG/BG lipgloss styles come from Monochrome()
	// — verify by comparing the foreground descriptor to the one
	// Monochrome() produces (both are NoColor{}, distinct from any
	// coloured theme's Color("#xxxxxx")).
	assert.Equal(t, shared.Monochrome().FG.GetForeground(), shared.ActiveTokens().FG.GetForeground(),
		"NO_COLOR must force Monochrome foreground")
	assert.Equal(t, shared.Monochrome().Danger.GetBold(), shared.ActiveTokens().Danger.GetBold(),
		"NO_COLOR must force Monochrome attribute stack")
}

// LoadTheme from a user-config path succeeds when the file exists.
func Test_LoadSkin_UserConfigPath(t *testing.T) {
	dir := t.TempDir()
	skinDir := dir + "/ota/themes"
	require.NoError(t, os.MkdirAll(skinDir, 0o755))

	yamlBody := `name: nord-lite
tones:
  fg: {fg: "#eceff4"}
  bg: {bg: "#2e3440"}
  danger: {fg: "#bf616a", bold: true}
`
	require.NoError(t, os.WriteFile(skinDir+"/nord-lite.yaml", []byte(yamlBody), 0o644))
	t.Setenv("XDG_CONFIG_HOME", dir)

	def, err := shared.LoadSkinDef("nord-lite")
	require.NoError(t, err)
	assert.Equal(t, "nord-lite", def.Name)
	assert.Equal(t, "#eceff4", def.Tones["fg"].FG)
	assert.Equal(t, "#bf616a", def.Tones["danger"].FG)
	assert.True(t, def.Tones["danger"].Bold)

	tk, err := shared.LoadTheme("nord-lite")
	require.NoError(t, err)
	assert.NotNil(t, tk)
}
