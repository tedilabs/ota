package app_test

// MW-8 — bulk lifecycle actions integration. Exercises the whole
// pipeline: multi-select on the Users list → `:deactivate` palette
// → bulk confirm modal → sequential port dispatch → completion
// signal + selection clear.

import (
	"context"
	"errors"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tedilabs/ota/internal/app"
	"github.com/tedilabs/ota/internal/clock"
	"github.com/tedilabs/ota/internal/domain"
	"github.com/tedilabs/ota/internal/keys"
	"github.com/tedilabs/ota/internal/tui/shared"
)

// bulkRecordingPort records every lifecycle call so bulk tests can
// assert BOTH the count and the argument order the runner dispatched.
type bulkRecordingPort struct {
	users             []domain.User
	deactivateCalls   []string
	deactivateErrIdx  int             // when > 0, the N-th call (1-based) returns an error
	deactivateFailIDs map[string]bool // when non-nil, matching IDs return an error
}

func (p *bulkRecordingPort) List(_ context.Context, _ domain.UsersQuery) (domain.Iterator[domain.User], error) {
	return &recordingIter{remaining: p.users}, nil
}
func (p *bulkRecordingPort) Get(_ context.Context, id string) (domain.User, error) {
	for _, u := range p.users {
		if u.ID == id || u.Profile.Login == id {
			return u, nil
		}
	}
	return domain.User{}, domain.ErrNotFound
}
func (p *bulkRecordingPort) ListGroups(_ context.Context, _ string) ([]domain.Group, error) {
	return nil, nil
}
func (p *bulkRecordingPort) ListFactors(_ context.Context, _ string) ([]domain.Factor, error) {
	return nil, nil
}
func (p *bulkRecordingPort) ListAppLinks(_ context.Context, _ string) ([]domain.AppLink, error) {
	return nil, nil
}
func (p *bulkRecordingPort) ResetPassword(_ context.Context, _ string, _ bool) (string, error) {
	return "", nil
}
func (p *bulkRecordingPort) Unlock(_ context.Context, _ string) error       { return nil }
func (p *bulkRecordingPort) ResetFactors(_ context.Context, _ string) error { return nil }
func (p *bulkRecordingPort) Activate(_ context.Context, _ string, _ bool) error {
	return nil
}
func (p *bulkRecordingPort) Deactivate(_ context.Context, id string, _ bool) error {
	p.deactivateCalls = append(p.deactivateCalls, id)
	if p.deactivateFailIDs[id] {
		return errors.New("simulated deactivate failure")
	}
	return nil
}
func (p *bulkRecordingPort) ExpirePassword(_ context.Context, _ string) error { return nil }
func (p *bulkRecordingPort) Suspend(_ context.Context, _ string) error        { return nil }
func (p *bulkRecordingPort) Unsuspend(_ context.Context, _ string) error      { return nil }
func (p *bulkRecordingPort) Delete(_ context.Context, _ string) error         { return nil }
func (p *bulkRecordingPort) UpdateProfile(_ context.Context, _ string, _ domain.UserProfilePatch) (domain.User, error) {
	return domain.User{}, nil
}

func init() {
	// Bulk runner defaults to 50ms between calls (spec) — but no
	// integration test needs to actually wait. Neuter the sleep so
	// the runner completes instantaneously; the timing is a live-
	// server concern, not a unit-test one.
	app.SetBulkSleepForTests(func(time.Duration) {})
}

// newAppWithBulk seeds the App Shell with the Users screen already
// showing a 3-user list.
func newAppWithBulk(t *testing.T, port domain.UsersPort) app.Model {
	t.Helper()
	keymap, _, err := keys.Resolve(nil)
	require.NoError(t, err)
	m := app.New(app.Deps{
		Keys:      keymap,
		Clock:     clock.Real(),
		Profile:   "test",
		OrgURL:    "https://acme.okta.com",
		UsersPort: port,
	})
	if init := m.Init(); init != nil {
		if msg := init(); msg != nil {
			updated, _ := m.Update(msg)
			m = updated.(app.Model)
		}
	}
	// Make sure the Users child sees a WindowSizeMsg so its layout
	// initialises the visible slice.
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	return updated.(app.Model)
}

// pinRows drives Space presses so the first n visible rows land in
// the multi-select set. Assumes cursor starts at row 0.
func pinRows(t *testing.T, m app.Model, n int) app.Model {
	t.Helper()
	for i := 0; i < n; i++ {
		updated, _ := m.Update(tea.KeyMsg{Type: tea.KeySpace})
		m = updated.(app.Model)
		if i < n-1 {
			updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
			m = updated.(app.Model)
		}
	}
	return m
}

// Test_BulkDeactivate_ConfirmWordingRendersCount — with 3 rows
// pinned via Space, `:deactivate` opens the bulk confirm modal that
// reads "Deactivate user for 3 users?" (or the equivalent phrasing
// the App Shell chose) and previews all three logins.
func Test_BulkDeactivate_ConfirmWordingRendersCount(t *testing.T) {
	t.Parallel()

	port := &bulkRecordingPort{users: []domain.User{
		{ID: "00u_a", Status: domain.UserStatusActive, Profile: domain.UserProfile{Login: "a@x.com"}},
		{ID: "00u_b", Status: domain.UserStatusActive, Profile: domain.UserProfile{Login: "b@x.com"}},
		{ID: "00u_c", Status: domain.UserStatusActive, Profile: domain.UserProfile{Login: "c@x.com"}},
	}}
	m := newAppWithBulk(t, port)
	m = pinRows(t, m, 3)

	m = typePalette(t, m, "deactivate")

	view := m.View()
	assert.Contains(t, view, "3 users",
		"bulk confirm modal must surface the pinned count in the headline")
	assert.Contains(t, view, "a@x.com",
		"bulk confirm modal must preview the first pinned login")
	assert.Contains(t, view, "c@x.com",
		"bulk confirm modal must include every login when the set fits in the preview")
	assert.Contains(t, view, "Deactivate",
		"bulk confirm modal must carry the action label")
}

// Test_BulkDeactivate_TrailerWhenOver3Rows — the preview lists the
// first 3 logins and appends "… and N more" when the set is larger.
func Test_BulkDeactivate_TrailerWhenOver3Rows(t *testing.T) {
	t.Parallel()

	port := &bulkRecordingPort{users: []domain.User{
		{ID: "00u_a", Status: domain.UserStatusActive, Profile: domain.UserProfile{Login: "a@x.com"}},
		{ID: "00u_b", Status: domain.UserStatusActive, Profile: domain.UserProfile{Login: "b@x.com"}},
		{ID: "00u_c", Status: domain.UserStatusActive, Profile: domain.UserProfile{Login: "c@x.com"}},
		{ID: "00u_d", Status: domain.UserStatusActive, Profile: domain.UserProfile{Login: "d@x.com"}},
		{ID: "00u_e", Status: domain.UserStatusActive, Profile: domain.UserProfile{Login: "e@x.com"}},
	}}
	m := newAppWithBulk(t, port)
	m = pinRows(t, m, 5)

	m = typePalette(t, m, "deactivate")

	view := m.View()
	assert.Contains(t, view, "5 users",
		"headline must carry the full count")
	assert.Contains(t, view, "and 2 more",
		"preview must trail with the remaining count when > 3 rows pinned")
	// e@x.com is legitimately visible under the modal (the App Shell
	// dims the body but keeps peek-through cells around the popup),
	// so we can't assert its absence from the whole View — but it
	// must NOT appear inside the modal's own preview lines.
	assert.NotContains(t, view, "• e@x.com",
		"the preview bullet list must stop at 3 entries — e@x.com should only be visible through the dimmed body, never bulleted inside the modal")
}

// Test_BulkDeactivate_ConfirmYFiresPortForEveryRow — pressing y on
// the bulk confirm runs the sequence: Deactivate must be called
// once per pinned user, in visible-list order.
func Test_BulkDeactivate_ConfirmYFiresPortForEveryRow(t *testing.T) {
	t.Parallel()

	port := &bulkRecordingPort{users: []domain.User{
		{ID: "00u_a", Status: domain.UserStatusActive, Profile: domain.UserProfile{Login: "a@x.com"}},
		{ID: "00u_b", Status: domain.UserStatusActive, Profile: domain.UserProfile{Login: "b@x.com"}},
		{ID: "00u_c", Status: domain.UserStatusActive, Profile: domain.UserProfile{Login: "c@x.com"}},
	}}
	m := newAppWithBulk(t, port)
	m = pinRows(t, m, 3)
	m = typePalette(t, m, "deactivate")

	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'y'}})
	m = updated.(app.Model)
	require.NotNil(t, cmd, "y on the bulk confirm must fire the runner Cmd")

	// Drain the runner Cmd — it fires every port call synchronously
	// inside its goroutine and returns a completion Msg.
	_ = cmd()

	assert.Equal(t, []string{"00u_a", "00u_b", "00u_c"}, port.deactivateCalls,
		"bulk runner must dispatch Deactivate once per pinned row, in list order")
}

// Test_BulkDeactivate_CompletionSignalsClear — the runner's tail
// message drives the App Shell to (a) surface a completion toast,
// (b) broadcast shared.ClearSelectionMsg so the active list drops
// its selection set, and (c) refresh the screen.
func Test_BulkDeactivate_CompletionSignalsClear(t *testing.T) {
	t.Parallel()

	port := &bulkRecordingPort{users: []domain.User{
		{ID: "00u_a", Status: domain.UserStatusActive, Profile: domain.UserProfile{Login: "a@x.com"}},
		{ID: "00u_b", Status: domain.UserStatusActive, Profile: domain.UserProfile{Login: "b@x.com"}},
	}}
	m := newAppWithBulk(t, port)
	m = pinRows(t, m, 2)
	m = typePalette(t, m, "deactivate")

	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'y'}})
	m = updated.(app.Model)
	require.NotNil(t, cmd)

	// Fire the runner Cmd → returns the bulk-completed Msg.
	completionMsg := cmd()
	require.NotNil(t, completionMsg,
		"bulk runner must emit a completion Msg on exit")

	// Drive the completion Msg through Update; the App Shell fans it
	// out as ToastMsg + ClearSelectionMsg + RefreshScreenMsg via
	// tea.Batch. Drain the Batch and classify each Msg.
	updated2, batched := m.Update(completionMsg)
	m = updated2.(app.Model)
	require.NotNil(t, batched, "completion Msg must trigger a fan-out Batch")

	var sawToast, sawClear, sawRefresh bool
	for _, msg := range drainCmd(batched) {
		switch msg.(type) {
		case shared.ToastMsg:
			sawToast = true
		case shared.ClearSelectionMsg:
			sawClear = true
		case shared.RefreshScreenMsg:
			sawRefresh = true
		}
	}

	assert.True(t, sawToast, "completion must emit a summary ToastMsg")
	assert.True(t, sawClear, "completion must emit shared.ClearSelectionMsg")
	assert.True(t, sawRefresh, "completion must emit shared.RefreshScreenMsg")
}

// Test_SingleUser_StillRoutesThroughSingleFlow — with NO rows pinned
// via Space, `:deactivate` behaves exactly as before: the confirm
// modal targets the cursor row (not "N users") and the runner fires
// exactly one port call.
func Test_SingleUser_StillRoutesThroughSingleFlow(t *testing.T) {
	t.Parallel()

	port := &bulkRecordingPort{users: []domain.User{
		{ID: "00u_a", Status: domain.UserStatusActive, Profile: domain.UserProfile{Login: "a@x.com"}},
		{ID: "00u_b", Status: domain.UserStatusActive, Profile: domain.UserProfile{Login: "b@x.com"}},
	}}
	m := newAppWithBulk(t, port)
	// No Space / V — SelectedUsers() stays empty. The App Shell must
	// fall back to the single-user path.
	m = typePalette(t, m, "deactivate")

	view := m.View()
	assert.NotContains(t, view, "2 users",
		"single-user path must not read the bulk wording")
	assert.Contains(t, view, "a@x.com",
		"single-user modal targets the cursor row (alice)")

	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'y'}})
	m = updated.(app.Model)
	require.NotNil(t, cmd)
	_ = cmd()

	assert.Equal(t, []string{"00u_a"}, port.deactivateCalls,
		"single-user path must fire exactly one Deactivate call")
}

// Test_BulkDeactivate_SummaryNamesFailedLogins — when the port fails
// on a subset of the pinned users, the completion summary must (a)
// still count ok/failed correctly and (b) name every failed login
// so the operator knows which users to retry. Bare `"3 ok, 2 failed"`
// wording (PR #9 pre-review) forces the operator back to the logs
// to figure out who broke.
func Test_BulkDeactivate_SummaryNamesFailedLogins(t *testing.T) {
	t.Parallel()

	port := &bulkRecordingPort{
		users: []domain.User{
			{ID: "00u_a", Status: domain.UserStatusActive, Profile: domain.UserProfile{Login: "alice@x.com"}},
			{ID: "00u_b", Status: domain.UserStatusActive, Profile: domain.UserProfile{Login: "bob@x.com"}},
			{ID: "00u_c", Status: domain.UserStatusActive, Profile: domain.UserProfile{Login: "carol@x.com"}},
		},
		deactivateFailIDs: map[string]bool{
			"00u_a": true,
			"00u_c": true,
		},
	}
	m := newAppWithBulk(t, port)
	m = pinRows(t, m, 3)
	m = typePalette(t, m, "deactivate")

	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'y'}})
	m = updated.(app.Model)
	require.NotNil(t, cmd, "y on the bulk confirm must fire the runner Cmd")

	completionMsg := cmd()
	require.NotNil(t, completionMsg)

	// Fan-out via Update — the summary toast is one of the batched Msgs.
	updated2, batched := m.Update(completionMsg)
	_ = updated2
	require.NotNil(t, batched)

	var toastText string
	for _, msg := range drainCmd(batched) {
		if tm, ok := msg.(shared.ToastMsg); ok {
			toastText = tm.Text
		}
	}
	require.NotEmpty(t, toastText, "completion must emit a summary ToastMsg")

	assert.Contains(t, toastText, "1 ok",
		"summary must count successful port calls")
	assert.Contains(t, toastText, "2 failed",
		"summary must count failed port calls")
	assert.Contains(t, toastText, "alice@x.com",
		"summary must name the first failed login so the operator knows who to retry")
	assert.Contains(t, toastText, "carol@x.com",
		"summary must name every failed login, not just the first")
	assert.NotContains(t, toastText, "bob@x.com",
		"summary must NOT list bob — bob's port call succeeded")
}

// Test_BulkDeactivate_SummaryFallsBackToIDForBlankLogin — SCIM-
// provisioned edge cases can have blank Profile.Login. The failure
// summary must fall back to the User ID rather than emit an empty
// slot.
func Test_BulkDeactivate_SummaryFallsBackToIDForBlankLogin(t *testing.T) {
	t.Parallel()

	port := &bulkRecordingPort{
		users: []domain.User{
			{ID: "00u_blank", Status: domain.UserStatusActive, Profile: domain.UserProfile{Login: ""}},
		},
		deactivateFailIDs: map[string]bool{
			"00u_blank": true,
		},
	}
	m := newAppWithBulk(t, port)
	m = pinRows(t, m, 1)
	m = typePalette(t, m, "deactivate")

	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'y'}})
	m = updated.(app.Model)
	require.NotNil(t, cmd)

	completionMsg := cmd()
	require.NotNil(t, completionMsg)

	_, batched := m.Update(completionMsg)
	require.NotNil(t, batched)

	var toastText string
	for _, msg := range drainCmd(batched) {
		if tm, ok := msg.(shared.ToastMsg); ok {
			toastText = tm.Text
		}
	}
	assert.Contains(t, toastText, "00u_blank",
		"summary must fall back to the User ID when Profile.Login is empty")
}

// drainCmd runs cmd() and unwraps any tea.BatchMsg it returns so
// tests can inspect every leaf Msg the shell will process. tea.Batch
// returns a private BatchMsg (`[]tea.Cmd`) — recurse to flatten.
func drainCmd(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	msg := cmd()
	if msg == nil {
		return nil
	}
	if bm, ok := msg.(tea.BatchMsg); ok {
		var out []tea.Msg
		for _, c := range bm {
			out = append(out, drainCmd(c)...)
		}
		return out
	}
	return []tea.Msg{msg}
}
