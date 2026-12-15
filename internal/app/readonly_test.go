package app_test

// QW-2 — --readonly CLI flag blocks every write-flow entry point and
// surfaces a "read-only mode — write ops disabled" toast, plus stamps
// a READONLY chrome badge for the session.

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tedilabs/ota/internal/app"
	"github.com/tedilabs/ota/internal/clock"
	"github.com/tedilabs/ota/internal/domain"
	"github.com/tedilabs/ota/internal/keys"
	"github.com/tedilabs/ota/internal/tui/shared"
)

func newReadOnlyApp(t *testing.T) app.Model {
	t.Helper()
	keymap, _, err := keys.Resolve(nil)
	require.NoError(t, err)
	return app.New(app.Deps{
		ReadOnly: true,
		Clock:    clock.Real(),
		Keys:     keymap,
	})
}

// assertReadOnlyToast runs the returned cmd, ensures it emits a
// ToastMsg matching the canonical read-only text.
func assertReadOnlyToast(t *testing.T, cmd tea.Cmd) {
	t.Helper()
	require.NotNil(t, cmd, "read-only gate must emit a toast Cmd")
	msg := cmd()
	toast, ok := msg.(app.ToastMsg)
	require.Truef(t, ok, "cmd must produce app.ToastMsg, got %T", msg)
	assert.Contains(t, toast.Text, "read-only mode",
		"toast text must call out the read-only mode guardrail")
}

// QW-2 — OpenUserEditMsg must not push ScreenUserEdit and must fire
// the read-only toast when Deps.ReadOnly is set.
func Test_ReadOnly_OpenUserEditMsg_BlockedWithToast(t *testing.T) {
	t.Parallel()
	m := newReadOnlyApp(t)

	updated, cmd := m.Update(shared.OpenUserEditMsg{ID: "00u_alice"})
	updatedModel, ok := updated.(app.Model)
	require.True(t, ok)

	assert.NotEqual(t, "user-edit", app.ActiveScreenName(updatedModel),
		"read-only mode must not push ScreenUserEdit")
	assertReadOnlyToast(t, cmd)
}

// QW-2 — OpenStatusPickerMsg must not open the status picker overlay
// when read-only is active.
func Test_ReadOnly_OpenStatusPickerMsg_BlockedWithToast(t *testing.T) {
	t.Parallel()
	m := newReadOnlyApp(t)

	user := domain.User{ID: "00u_alice", Status: domain.UserStatusActive}
	updated, cmd := m.Update(shared.OpenStatusPickerMsg{User: user})
	updatedModel, ok := updated.(app.Model)
	require.True(t, ok)

	assert.Equal(t, app.OverlayNone, updatedModel.Overlay(),
		"read-only mode must not open the status picker overlay")
	assertReadOnlyToast(t, cmd)
}

// QW-2 — palette write commands like :reset-password are gated too.
func Test_ReadOnly_PaletteResetPassword_BlockedWithToast(t *testing.T) {
	t.Parallel()
	m := newReadOnlyApp(t)

	// `:` returns openCmdPaletteCmd. Run it and feed the resulting
	// Msg back so the overlay actually opens before typing the verb.
	_, openCmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(":")})
	require.NotNil(t, openCmd, "`:` must return the openCmdPaletteCmd")
	next, _ := m.Update(openCmd())
	mm, ok := next.(app.Model)
	require.True(t, ok)
	require.Equal(t, app.OverlayPalette, mm.Overlay(),
		"`:` must open the palette overlay")

	for _, r := range "reset-password" {
		next, _ = mm.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		mm = next.(app.Model)
	}
	next, cmd := mm.Update(tea.KeyMsg{Type: tea.KeyEnter})
	mm, ok = next.(app.Model)
	require.True(t, ok)

	assert.Equal(t, app.OverlayNone, mm.Overlay(),
		"palette write command must not open the action-confirm overlay in read-only mode")
	assertReadOnlyToast(t, cmd)
}

// QW-2 — shared.OpenScreenMsg is the cross-screen drill-down path
// (e.g., a Detail row jumping straight to an edit form). screenFromName
// resolves write-screen aliases like "user-edit" / "edit" too, so this
// handler must apply the same read-only gate SwitchScreenMsg and
// ScreenChangeMsg use — otherwise a drill-down bypasses --readonly.
func Test_ReadOnly_OpenScreenMsg_UserEdit_BlockedWithToast(t *testing.T) {
	t.Parallel()
	m := newReadOnlyApp(t)

	before := app.ActiveScreenName(m)
	updated, cmd := m.Update(shared.OpenScreenMsg{Target: "user-edit"})
	updatedModel, ok := updated.(app.Model)
	require.True(t, ok)

	assert.Equal(t, before, app.ActiveScreenName(updatedModel),
		"read-only mode must not push ScreenUserEdit via OpenScreenMsg")
	assert.NotEqual(t, "user-edit", app.ActiveScreenName(updatedModel),
		"active screen must not become user-edit under --readonly")
	assertReadOnlyToast(t, cmd)
}

// QW-2 — the READONLY chrome badge shows up in the rendered View so
// operators can see the guardrail at a glance.
func Test_ReadOnly_View_StampsReadOnlyBadge(t *testing.T) {
	t.Parallel()
	m := newReadOnlyApp(t)
	// Prime the chrome with a WindowSizeMsg so View() renders the full
	// chrome (title bar + status row + body + footer).
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	mm, ok := next.(app.Model)
	require.True(t, ok)
	view := mm.View()
	assert.True(t, strings.Contains(view, "READONLY"),
		"chrome must stamp the READONLY badge when Deps.ReadOnly is true")
}

// QW-2 — read-only must be off by default so the badge does not show
// up on a stock boot.
func Test_ReadOnly_Default_False_NoBadge(t *testing.T) {
	t.Parallel()
	keymap, _, err := keys.Resolve(nil)
	require.NoError(t, err)
	m := app.New(app.Deps{Clock: clock.Real(), Keys: keymap})
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	mm, ok := next.(app.Model)
	require.True(t, ok)
	view := mm.View()
	assert.False(t, strings.Contains(view, "READONLY"),
		"stock boot must not stamp the READONLY badge")
}
