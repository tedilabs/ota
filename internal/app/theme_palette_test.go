package app_test

// MW-10 — palette + Deps.Theme smoke tests. Pins the contract that
//   - `app.New(Deps{Theme: "light"})` swaps the shared active theme
//   - `:theme light` typed through the palette overlay hot-swaps and
//     leaves the app on its current screen (no navigation side-effect)
//   - `:theme nope` errors — the previous active theme stays put

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tedilabs/ota/internal/app"
	"github.com/tedilabs/ota/internal/tui/shared"
)

func Test_Deps_Skin_SetsActiveSkin(t *testing.T) {
	// Restore the default afterwards so this test can't leak into
	// other packages sharing the same shared.SetActiveTheme state.
	t.Cleanup(func() { _, _ = shared.SetActiveTheme("dark") })

	_ = app.New(app.Deps{
		InitialScreen: app.ScreenUsers,
		Theme:          "light",
	})
	assert.Equal(t, "light", shared.ActiveSkinName(),
		"app.New(Deps{Theme:\"light\"}) must call SetActiveTheme")
}

func Test_Palette_SkinCommand_HotSwaps(t *testing.T) {
	t.Cleanup(func() { _, _ = shared.SetActiveTheme("dark") })

	_, err := shared.SetActiveTheme("dark")
	require.NoError(t, err)

	m := app.New(app.Deps{InitialScreen: app.ScreenUsers})
	got := drivePalette(t, m, "theme light")

	assert.Equal(t, "users", app.ActiveScreenName(got),
		":theme must not change the active screen")
	assert.Equal(t, "light", shared.ActiveSkinName(),
		":theme light must swap the active theme")
}

func Test_Palette_SkinCommand_UnknownName(t *testing.T) {
	t.Cleanup(func() { _, _ = shared.SetActiveTheme("dark") })

	_, err := shared.SetActiveTheme("dark")
	require.NoError(t, err)

	m := app.New(app.Deps{InitialScreen: app.ScreenUsers})
	_ = drivePalette(t, m, "theme nope-does-not-exist")

	assert.Equal(t, "dark", shared.ActiveSkinName(),
		":theme nope must leave the previous active theme untouched")
}

// drivePalette opens the palette, types cmd, hits Enter, and drains
// the resulting Cmd chain. Returns the resulting Model.
func drivePalette(t *testing.T, m app.Model, cmd string) app.Model {
	t.Helper()

	updated, c := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(":")})
	model := updated.(app.Model)
	if c != nil {
		if msg := c(); msg != nil {
			updated, _ = model.Update(msg)
			model = updated.(app.Model)
		}
	}
	for _, r := range cmd {
		updated, _ = model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		model = updated.(app.Model)
	}
	updated, c = model.Update(tea.KeyMsg{Type: tea.KeyEnter})
	model = updated.(app.Model)
	if c != nil {
		if msg := c(); msg != nil {
			updated, _ = model.Update(msg)
			model = updated.(app.Model)
		}
	}
	return model
}
