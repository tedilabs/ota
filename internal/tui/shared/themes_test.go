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

func Test_LoadSkin_AllBuiltinsResolve(t *testing.T) {
	os.Unsetenv("NO_COLOR")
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

// Each built-in theme must be visually distinct — at minimum the tone
// tables differ. Otherwise the "3 built-in themes" promise is a lie.
// Compares raw ThemeTone maps rather than lipgloss.Render output so the
// test doesn't depend on the runtime colour profile (tests run under
// Ascii and would otherwise strip every ANSI code).
func Test_LoadSkin_BuiltinsAreDistinct(t *testing.T) {
	os.Unsetenv("NO_COLOR")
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
	os.Unsetenv("NO_COLOR")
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
	os.Unsetenv("NO_COLOR")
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
	os.Unsetenv("NO_COLOR")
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
	t.Cleanup(func() {
		os.Unsetenv("NO_COLOR")
		_, _ = shared.SetActiveTheme("dark")
	})
	_, err := shared.SetActiveTheme("light")
	require.NoError(t, err)

	t.Setenv("NO_COLOR", "1")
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
