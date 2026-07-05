package users_test

// MW-8 — Users list multi-select (Space/V/Esc) + SelectedUsers() +
// SEL chrome badge. Assertions here stop at the ListModel boundary;
// the App Shell → bulk runner integration lives in
// internal/app/user_bulk_actions_test.go.

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tedilabs/ota/internal/domain"
	"github.com/tedilabs/ota/internal/tui/shared"
	"github.com/tedilabs/ota/internal/tui/users"
)

// listHarness seeds a ListModel with 3 users so Space / V / j / k
// have room to move without touching a UsersPort.
func listHarness(t *testing.T) users.ListModel {
	t.Helper()
	seed := []domain.User{
		{ID: "00u_alice", Profile: domain.UserProfile{Login: "alice@acme.com"}, Status: domain.UserStatusActive},
		{ID: "00u_bob", Profile: domain.UserProfile{Login: "bob@acme.com"}, Status: domain.UserStatusActive},
		{ID: "00u_carol", Profile: domain.UserProfile{Login: "carol@acme.com"}, Status: domain.UserStatusActive},
	}
	return users.NewListModel(users.Deps{
		InitialUsers: seed,
		Width:        120,
		Height:       30,
	})
}

func spaceKey() tea.KeyMsg { return tea.KeyMsg{Type: tea.KeySpace} }
func runeKey(r rune) tea.KeyMsg {
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}}
}
func selBadgeValue(m users.ListModel) string {
	for _, b := range m.StatusBadges() {
		if b.Key == "SEL" {
			return b.Value
		}
	}
	return ""
}

// Test_MultiSelect_SpaceTogglesCursorRow — Space adds the cursor row
// to SelectedUsers(); pressing Space again removes it. The SEL
// chrome badge tracks the count.
func Test_MultiSelect_SpaceTogglesCursorRow(t *testing.T) {
	t.Parallel()
	m := listHarness(t)

	// Precondition: nothing selected, SEL badge absent.
	require.Empty(t, m.SelectedIDs())
	assert.Empty(t, selBadgeValue(m))

	// Space on cursor row 0 → alice pinned.
	updated, _ := m.Update(spaceKey())
	m = updated.(users.ListModel)

	require.Equal(t, []string{"00u_alice"}, m.SelectedIDs(),
		"Space must pin the cursor row's ID into SelectedIDs")
	assert.Equal(t, "1", selBadgeValue(m),
		"SEL chrome badge must count exactly 1")

	// Space again on the same row → alice unpinned.
	updated, _ = m.Update(spaceKey())
	m = updated.(users.ListModel)

	assert.Empty(t, m.SelectedIDs(),
		"a second Space on the same row must remove the pin")
	assert.Empty(t, selBadgeValue(m),
		"SEL badge collapses to empty when the set is empty")
}

// Test_MultiSelect_SpaceRuneVariant covers the KeyRunes[' '] variant
// some terminals emit instead of tea.KeySpace.
func Test_MultiSelect_SpaceRuneVariant(t *testing.T) {
	t.Parallel()
	m := listHarness(t)

	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{' '}})
	m = updated.(users.ListModel)

	require.Equal(t, []string{"00u_alice"}, m.SelectedIDs(),
		"Space-as-rune must reach the same toggle handler")
}

// Test_MultiSelect_VEntersVisualJExtends — uppercase V enters
// visual-select mode; j extends the range downward so alice + bob
// end up pinned.
func Test_MultiSelect_VEntersVisualJExtends(t *testing.T) {
	t.Parallel()
	m := listHarness(t)

	updated, _ := m.Update(runeKey('V'))
	m = updated.(users.ListModel)
	require.Equal(t, []string{"00u_alice"}, m.SelectedIDs(),
		"V-entry pins the anchor row (alice) as a single-row selection")

	updated, _ = m.Update(runeKey('j'))
	m = updated.(users.ListModel)

	assert.Equal(t, []string{"00u_alice", "00u_bob"}, m.SelectedIDs(),
		"j while V is active must extend the selection to the next row")
}

// Test_MultiSelect_VVisualKShrinksBackToAnchor — after V j j, pressing
// k unpins the last row but keeps the anchor pinned. Vim visual mode
// treats the range as inclusive of the anchor, so shrinking back to
// the anchor leaves that row alone.
func Test_MultiSelect_VVisualKShrinksBackToAnchor(t *testing.T) {
	t.Parallel()
	m := listHarness(t)

	// V anchors at alice; j x2 extends to carol.
	m = advance(t, m, runeKey('V'), runeKey('j'), runeKey('j'))
	require.Equal(t, []string{"00u_alice", "00u_bob", "00u_carol"}, m.SelectedIDs())

	// k shrinks back to alice + bob.
	updated, _ := m.Update(runeKey('k'))
	m = updated.(users.ListModel)

	assert.Equal(t, []string{"00u_alice", "00u_bob"}, m.SelectedIDs(),
		"k must trim the visual range when moving toward the anchor")
}

// Test_MultiSelect_EscClearsSelectionAndVisual — Esc drops both the
// bulkVisual mode flag and every pinned row.
func Test_MultiSelect_EscClearsSelectionAndVisual(t *testing.T) {
	t.Parallel()
	m := listHarness(t)

	m = advance(t, m, runeKey('V'), runeKey('j'))
	require.Len(t, m.SelectedIDs(), 2, "precondition: 2 rows pinned via V+j")

	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = updated.(users.ListModel)

	assert.Empty(t, m.SelectedIDs(),
		"Esc must drop every pinned row — matches Vim visual-mode Esc")
	assert.Empty(t, selBadgeValue(m),
		"Esc must also clear the SEL badge (badge follows the set)")
}

// Test_MultiSelect_EscEscapeWillActReturnsTrue — while selection is
// non-empty, the App Shell's EscapeWillAct check must report true so
// Esc doesn't pop the nav frame out from under the operator before
// the local Esc handler runs.
func Test_MultiSelect_EscapeWillActReflectsSelection(t *testing.T) {
	t.Parallel()
	m := listHarness(t)
	require.False(t, m.EscapeWillAct(),
		"precondition: empty selection means Esc doesn't do anything local")

	updated, _ := m.Update(spaceKey())
	m = updated.(users.ListModel)

	assert.True(t, m.EscapeWillAct(),
		"a non-empty selection must gate Esc so the nav-pop doesn't win")
}

// Test_MultiSelect_RefreshClearsSelection — RefreshScreenMsg drops
// the multi-select set (user-triggered refresh is a hard reset per
// MW-8 spec).
func Test_MultiSelect_RefreshClearsSelection(t *testing.T) {
	t.Parallel()
	m := listHarness(t)
	m = advance(t, m, spaceKey(), tea.KeyMsg{Type: tea.KeyDown}, spaceKey())
	require.Len(t, m.SelectedIDs(), 2)

	updated, _ := m.Update(shared.RefreshScreenMsg{})
	m = updated.(users.ListModel)

	assert.Empty(t, m.SelectedIDs(),
		"RefreshScreenMsg (`R` / post-action) must clear the selection")
}

// Test_MultiSelect_ClearSelectionMsgClears — the App Shell emits
// shared.ClearSelectionMsg after a successful bulk completion; the
// list drops selection on receipt.
func Test_MultiSelect_ClearSelectionMsgClears(t *testing.T) {
	t.Parallel()
	m := listHarness(t)
	m = advance(t, m, spaceKey())
	require.Len(t, m.SelectedIDs(), 1)

	updated, _ := m.Update(shared.ClearSelectionMsg{})
	m = updated.(users.ListModel)

	assert.Empty(t, m.SelectedIDs())
}

// Test_MultiSelect_SelectedUsersReturnsSnapshot — bulk runner needs
// the whole domain.User (login + status), not just IDs.
func Test_MultiSelect_SelectedUsersReturnsSnapshot(t *testing.T) {
	t.Parallel()
	m := listHarness(t)
	m = advance(t, m, spaceKey(), tea.KeyMsg{Type: tea.KeyDown}, spaceKey())

	users := m.SelectedUsers()
	require.Len(t, users, 2)
	assert.Equal(t, "alice@acme.com", users[0].Profile.Login)
	assert.Equal(t, "bob@acme.com", users[1].Profile.Login)
}

// Test_MultiSelect_FilterHidesSelectedButKeepsInBulkSet — the bug
// from PR #9 review: SelectedIDs() / SelectedUsers() used to iterate
// visible() so a client-side `/` filter would silently drop already-
// pinned rows from the bulk target set. Pin all three rows, then
// filter to just carol — SelectedIDs() must still return every pin.
func Test_MultiSelect_FilterHidesSelectedButKeepsInBulkSet(t *testing.T) {
	t.Parallel()
	m := listHarness(t)

	// Pin all three users via Space + Down.
	m = advance(t, m,
		spaceKey(),
		tea.KeyMsg{Type: tea.KeyDown}, spaceKey(),
		tea.KeyMsg{Type: tea.KeyDown}, spaceKey(),
	)
	require.Equal(t, []string{"00u_alice", "00u_bob", "00u_carol"}, m.SelectedIDs(),
		"precondition: all three rows pinned before any filter")

	// Open `/` filter and type "carol" so only carol matches visible().
	m = advance(t, m,
		runeKey('/'),
		runeKey('c'), runeKey('a'), runeKey('r'), runeKey('o'), runeKey('l'),
	)

	// The bulk runner MUST still see all three pinned users — the
	// filter is a display concern, not an intent-erasing action.
	assert.Equal(t, []string{"00u_alice", "00u_bob", "00u_carol"}, m.SelectedIDs(),
		"a client-side filter that hides selected rows must NOT drop them from SelectedIDs")

	users := m.SelectedUsers()
	require.Len(t, users, 3,
		"SelectedUsers() must mirror SelectedIDs() — filtered-out pins still ship to the bulk runner")
	assert.Equal(t, "alice@acme.com", users[0].Profile.Login)
	assert.Equal(t, "bob@acme.com", users[1].Profile.Login)
	assert.Equal(t, "carol@acme.com", users[2].Profile.Login)
}

// Test_MultiSelect_RowPrefixMarksSelected — the row prefix flips to
// `▪ ` for selected rows so operators glance at the list and read
// which rows are armed. Precedence: cursor > selected, so we pin
// alice first, then step cursor to bob before asserting so alice's
// row is visibly marked with the pin prefix.
func Test_MultiSelect_RowPrefixMarksSelected(t *testing.T) {
	t.Parallel()
	m := listHarness(t)
	m = advance(t, m, spaceKey(), tea.KeyMsg{Type: tea.KeyDown})

	view := m.View()
	assert.Contains(t, view, "▪ alice@acme.com",
		"selected non-cursor row must render with the ▪ pin prefix")
}

// advance runs a sequence of key presses against the model. Each
// press updates the model in place; cmds are drained but unused.
func advance(t *testing.T, m users.ListModel, msgs ...tea.KeyMsg) users.ListModel {
	t.Helper()
	for _, msg := range msgs {
		updated, _ := m.Update(msg)
		m = updated.(users.ListModel)
	}
	return m
}
