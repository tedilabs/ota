package app_test

// MW-10 — palette + Deps.Skin smoke tests. Pins the contract that
//   - `app.New(Deps{Skin: "light"})` swaps the shared active skin
//   - `:skin light` typed through the palette overlay hot-swaps and
//     leaves the app on its current screen (no navigation side-effect)
//   - `:skin nope` errors — the previous active skin stays put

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
	// other packages sharing the same shared.SetActiveSkin state.
	t.Cleanup(func() { _, _ = shared.SetActiveSkin("dark") })

	_ = app.New(app.Deps{
		InitialScreen: app.ScreenUsers,
		Skin:          "light",
	})
	assert.Equal(t, "light", shared.ActiveSkinName(),
		"app.New(Deps{Skin:\"light\"}) must call SetActiveSkin")
}

func Test_Palette_SkinCommand_HotSwaps(t *testing.T) {
	t.Cleanup(func() { _, _ = shared.SetActiveSkin("dark") })

	_, err := shared.SetActiveSkin("dark")
	require.NoError(t, err)

	m := app.New(app.Deps{InitialScreen: app.ScreenUsers})
	got := drivePalette(t, m, "skin light")

	assert.Equal(t, "users", app.ActiveScreenName(got),
		":skin must not change the active screen")
	assert.Equal(t, "light", shared.ActiveSkinName(),
		":skin light must swap the active skin")
}

func Test_Palette_SkinCommand_UnknownName(t *testing.T) {
	t.Cleanup(func() { _, _ = shared.SetActiveSkin("dark") })

	_, err := shared.SetActiveSkin("dark")
	require.NoError(t, err)

	m := app.New(app.Deps{InitialScreen: app.ScreenUsers})
	_ = drivePalette(t, m, "skin nope-does-not-exist")

	assert.Equal(t, "dark", shared.ActiveSkinName(),
		":skin nope must leave the previous active skin untouched")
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
