package app_test

// MW-1 — Entry-point routing for ScreenXRay.
//
// Two invariants pinned here:
//   1. shared.OpenXRayMsg pushes ScreenXRay onto the nav stack so
//      the App Shell routes the same regardless of which surface
//      emits it (`x` from list/detail, `:xray` palette, or a future
//      cross-screen drill-down).
//   2. The `:xray` palette command resolves via the canonical name.
//      The verb also carries a paletteCmdXRay kind that looks up the
//      selected user from the active screen, so a bare palette open
//      without a user context surfaces a toast rather than crashing.

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tedilabs/ota/internal/app"
	"github.com/tedilabs/ota/internal/domain"
	"github.com/tedilabs/ota/internal/tui/shared"
)

// Test_AppModel_OpenXRayMsg_PushesXRayScreen — MW-1 invariant.
func Test_AppModel_OpenXRayMsg_PushesXRayScreen(t *testing.T) {
	t.Parallel()
	m := newAppForEditEntry(t)
	updated, _ := m.Update(shared.OpenXRayMsg{User: domain.User{
		ID:      "00u_alice",
		Profile: domain.UserProfile{Login: "alice@acme.com"},
		Status:  domain.UserStatusActive,
	}})
	updatedModel, ok := updated.(app.Model)
	require.True(t, ok, "Update must return an app.Model")
	assert.Equal(t, "xray", app.ActiveScreenName(updatedModel),
		"MW-1: OpenXRayMsg must result in ScreenXRay being the active screen")
}

// Test_AppModel_SwitchScreen_XRay_ResolvesViaPalette — the canonical
// name maps to ScreenXRay.
func Test_AppModel_SwitchScreen_XRay_ResolvesViaPalette(t *testing.T) {
	t.Parallel()
	m := newAppForEditEntry(t)
	updated, _ := m.Update(app.SwitchScreenMsg{Target: "xray"})
	updatedModel, ok := updated.(app.Model)
	require.True(t, ok)
	assert.Equal(t, "xray", app.ActiveScreenName(updatedModel),
		"MW-1: 'xray' canonical name must resolve to ScreenXRay")
}
