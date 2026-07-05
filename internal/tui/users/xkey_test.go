package users_test

// MW-1 smoke test: `x` on the Users list with a selected row emits a
// shared.OpenXRayMsg carrying the cursor row's User. Mirrors the
// dkey_test.go structure so future entries into ScreenXRay stay
// gated by the same routing contract.

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tedilabs/ota/internal/clock"
	"github.com/tedilabs/ota/internal/tui/shared"
	"github.com/tedilabs/ota/internal/tui/users"
)

// Test_UsersList_XKey_EmitsOpenXRay verifies the `x` shortcut wires
// through to the shared.OpenXRayMsg the App Shell routes to
// ScreenXRay (MW-1). Fed straight from cursorUser() so the emitted
// user matches the highlighted row.
func Test_UsersList_XKey_EmitsOpenXRay(t *testing.T) {
	t.Parallel()

	m := users.NewListModel(users.Deps{
		Clock:        clock.NewFake(fixtureNow()),
		InitialUsers: sampleUsersFixture(),
		Width:        120,
		Height:       30,
	})

	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'x'}})
	_ = updated
	require.NotNil(t, cmd, "`x` on a list row must emit a Cmd (MW-1)")

	msg := cmd()
	require.NotNil(t, msg, "the emitted Cmd must produce a Msg")
	openMsg, ok := msg.(shared.OpenXRayMsg)
	require.Truef(t, ok, "`x` must emit shared.OpenXRayMsg, got %T", msg)
	assert.Equal(t, "00u00000001", openMsg.User.ID, "OpenXRayMsg must carry the cursor row's User")
	assert.Equal(t, "alice@acme.com", openMsg.User.Profile.Login)
}

// Test_UsersList_XKey_NoSelection_NoCmd — with an empty list, `x`
// must be a silent no-op so we don't fire an XRay fetch on nothing.
func Test_UsersList_XKey_NoSelection_NoCmd(t *testing.T) {
	t.Parallel()

	m := users.NewListModel(users.Deps{
		Clock:  clock.NewFake(fixtureNow()),
		Width:  120,
		Height: 30,
	})
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'x'}})
	assert.Nil(t, cmd, "`x` on an empty list must not emit a Cmd (MW-1)")
}
