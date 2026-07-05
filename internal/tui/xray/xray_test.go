package xray_test

// MW-1 XRay model tests. Drives the model with seeded ports and
// asserts the tree renders the four branches (Groups → Rules,
// Policies (opt-in), Apps + direct assignments) and that Enter on a
// Group node emits shared.OpenGroupDetailMsg.

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tedilabs/ota/internal/clock"
	"github.com/tedilabs/ota/internal/domain"
	"github.com/tedilabs/ota/internal/service/fakes"
	"github.com/tedilabs/ota/internal/testfx"
	"github.com/tedilabs/ota/internal/tui/shared"
	"github.com/tedilabs/ota/internal/tui/xray"
)

func init() { testfx.PinTestEnvironment() }

// drive delivers Cmds until quiescence — each Cmd's Msg is fed back
// into Update so async fetches settle synchronously. Handles nested
// tea.BatchMsg values (a Batch inside a Batch) by flattening them
// into a work queue before dispatching each concrete msg.
func drive(t *testing.T, m xray.Model, cmd tea.Cmd) xray.Model {
	t.Helper()
	pending := []tea.Cmd{cmd}
	for iter := 0; len(pending) > 0 && iter < 500; iter++ {
		c := pending[0]
		pending = pending[1:]
		if c == nil {
			continue
		}
		msg := c()
		if msg == nil {
			continue
		}
		if batch, ok := msg.(tea.BatchMsg); ok {
			pending = append(pending, batch...)
			continue
		}
		updated, cc := m.Update(msg)
		m = updated.(xray.Model)
		if cc != nil {
			pending = append(pending, cc)
		}
	}
	return m
}

func makeUser() domain.User {
	return domain.User{
		ID:      "00u_alice",
		Status:  domain.UserStatusActive,
		Profile: domain.UserProfile{Login: "alice@acme.com"},
	}
}

// Test_XRay_Renders_AllBranches drives the XRay Model with a
// UsersPortFake + GroupsPortFake + GroupRulesPortFake and asserts the
// tree View surfaces every fetched branch.
func Test_XRay_Renders_AllBranches(t *testing.T) {
	t.Parallel()

	up := fakes.NewUsersPort(t)
	up.ListGroupsFunc = func(_ context.Context, _ string) ([]domain.Group, error) {
		return []domain.Group{
			{ID: "00g_eng", Type: domain.GroupTypeOkta, Profile: domain.GroupProfile{Name: "acme-engineers"}},
		}, nil
	}
	up.ListAppLinksFunc = func(_ context.Context, _ string) ([]domain.AppLink, error) {
		return []domain.AppLink{
			{ID: "00oa_slack", Label: "Slack", AppName: "slack"},
		}, nil
	}

	gp := fakes.NewGroupsPort(t)
	gp.ListAppsFunc = func(_ context.Context, _ string) ([]domain.App, error) {
		return []domain.App{
			{ID: "00oa_sfdc", Label: "Salesforce", Name: "salesforce"},
			{ID: "00oa_gh", Label: "GitHub", Name: "github"},
		}, nil
	}

	rp := fakes.NewGroupRulesPort(t)
	rp.ListFunc = func(_ context.Context, _ domain.GroupRulesQuery) (domain.Iterator[domain.GroupRule], error) {
		return &sliceRules{items: []domain.GroupRule{
			{ID: "0pr_eng", Name: "engineers-rule", Status: domain.GroupRuleStatusActive, TargetGroupIDs: []string{"00g_eng"}},
			{ID: "0pr_other", Name: "sales-rule", Status: domain.GroupRuleStatusActive, TargetGroupIDs: []string{"00g_sales"}},
		}}, nil
	}

	pp := fakes.NewPoliciesPort(t)
	// PoliciesPort wired but never fetched — surfaces the opt-in
	// placeholder ("press P to load") which is the plan's default.

	m := xray.New(xray.Deps{
		User:           makeUser(),
		UsersPort:      up,
		GroupsPort:     gp,
		GroupRulesPort: rp,
		PoliciesPort:   pp,
		Width:          120,
		Height:         30,
	})
	m = drive(t, m, m.Init())

	got := testfx.StripANSI(m.View())
	// Header renders the user.
	assert.Contains(t, got, "alice@acme.com", "header must include the target user login")
	assert.Contains(t, got, "(ACTIVE)", "header must include the user status")
	// Sections.
	assert.Contains(t, got, "Groups (1)", "groups section must render count")
	assert.Contains(t, got, "acme-engineers", "group name must render")
	assert.Contains(t, got, "OKTA_GROUP", "group type must render")
	assert.Contains(t, got, "[2 apps]", "per-group app count must render")
	assert.Contains(t, got, "Salesforce", "per-group app entries must render")
	// Matching rule surfaces; non-matching rule stays hidden.
	assert.Contains(t, got, "engineers-rule", "matching rule must render under its group")
	assert.NotContains(t, got, "sales-rule", "non-matching rules must not render for this user")
	// Policies branch is opt-in.
	assert.Contains(t, got, "press P to load", "policies branch must default to opt-in placeholder")
	// Direct apps.
	assert.Contains(t, got, "Direct app assignments (1)")
	assert.Contains(t, got, "Slack")
	// Footer / count via app.Counter.
	vis, total := m.Count()
	assert.Greater(t, vis, 0, "at least one focusable row must exist")
	assert.Greater(t, total, vis, "total nodes exceed focusable rows (headers + text)")
}

// Test_XRay_EmptyGroups renders the "no dependencies" placeholder
// when the user has no assigned groups.
func Test_XRay_EmptyGroups(t *testing.T) {
	t.Parallel()

	up := fakes.NewUsersPort(t)
	up.ListGroupsFunc = func(_ context.Context, _ string) ([]domain.Group, error) {
		return nil, nil
	}
	up.ListAppLinksFunc = func(_ context.Context, _ string) ([]domain.AppLink, error) {
		return nil, nil
	}

	m := xray.New(xray.Deps{
		User:      makeUser(),
		UsersPort: up,
		Width:     120,
		Height:    30,
	})
	m = drive(t, m, m.Init())

	got := testfx.StripANSI(m.View())
	assert.Contains(t, got, "no dependencies", "empty state must render 'no dependencies'")
}

// Test_XRay_EnterOnGroup_EmitsOpenGroupDetail asserts Enter on the
// group row emits shared.OpenGroupDetailMsg{ID: group ID}.
func Test_XRay_EnterOnGroup_EmitsOpenGroupDetail(t *testing.T) {
	t.Parallel()

	up := fakes.NewUsersPort(t)
	up.ListGroupsFunc = func(_ context.Context, _ string) ([]domain.Group, error) {
		return []domain.Group{
			{ID: "00g_eng", Type: domain.GroupTypeOkta, Profile: domain.GroupProfile{Name: "acme-engineers"}},
		}, nil
	}
	// AppLinks + Rules return nothing so the cursor lands on the group.
	up.ListAppLinksFunc = func(_ context.Context, _ string) ([]domain.AppLink, error) { return nil, nil }
	rp := fakes.NewGroupRulesPort(t)
	rp.ListFunc = func(_ context.Context, _ domain.GroupRulesQuery) (domain.Iterator[domain.GroupRule], error) {
		return &sliceRules{}, nil
	}

	m := xray.New(xray.Deps{
		User:           makeUser(),
		UsersPort:      up,
		GroupRulesPort: rp,
		Width:          120,
		Height:         30,
	})
	m = drive(t, m, m.Init())

	// After loading, the first focusable row should be the group. Confirm
	// via the pre-move rendered view. Then press Enter.
	view := testfx.StripANSI(m.View())
	require.True(t, strings.Contains(view, "acme-engineers"), "sanity: group rendered")

	// The cursor lands on the first focusable row automatically. Enter
	// emits the shared.OpenGroupDetailMsg drill-down.
	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	_ = updated
	require.NotNil(t, cmd, "Enter on a focusable Group row must emit a Cmd")
	msg := cmd()
	require.NotNil(t, msg, "the emitted Cmd must produce a message")
	drilldown, ok := msg.(shared.OpenGroupDetailMsg)
	require.Truef(t, ok, "expected shared.OpenGroupDetailMsg, got %T", msg)
	assert.Equal(t, "00g_eng", drilldown.ID, "drill-down must carry the group's ID")
}

// Test_XRay_LastUpdated_StableAfterLoad pins a fake clock, drives the
// model to quiescence, and asserts LastUpdated() returns a stable
// non-zero timestamp — i.e., it does NOT re-read the clock on every
// call. Advances the fake clock after the stamp and re-reads to
// confirm no drift.
func Test_XRay_LastUpdated_StableAfterLoad(t *testing.T) {
	t.Parallel()

	up := fakes.NewUsersPort(t)
	up.ListGroupsFunc = func(_ context.Context, _ string) ([]domain.Group, error) {
		return []domain.Group{
			{ID: "00g_eng", Type: domain.GroupTypeOkta, Profile: domain.GroupProfile{Name: "acme-engineers"}},
		}, nil
	}
	up.ListAppLinksFunc = func(_ context.Context, _ string) ([]domain.AppLink, error) { return nil, nil }

	gp := fakes.NewGroupsPort(t)
	gp.ListAppsFunc = func(_ context.Context, _ string) ([]domain.App, error) { return nil, nil }

	rp := fakes.NewGroupRulesPort(t)
	rp.ListFunc = func(_ context.Context, _ domain.GroupRulesQuery) (domain.Iterator[domain.GroupRule], error) {
		return &sliceRules{}, nil
	}

	start := time.Date(2026, 1, 15, 12, 0, 0, 0, time.UTC)
	fake := clock.NewFake(start)

	m := xray.New(xray.Deps{
		User:           makeUser(),
		UsersPort:      up,
		GroupsPort:     gp,
		GroupRulesPort: rp,
		Clock:          fake,
		Width:          120,
		Height:         30,
	})
	m = drive(t, m, m.Init())

	first := m.LastUpdated()
	require.False(t, first.IsZero(), "LastUpdated must be stamped once every branch settles")
	assert.True(t, first.Equal(start), "LastUpdated must match the clock at the moment branches settled")

	// Advance the fake clock; LastUpdated must NOT drift with it.
	fake.Advance(30 * time.Second)
	second := m.LastUpdated()
	assert.True(t, second.Equal(first), "LastUpdated must be stable across successive reads (no drift)")

	third := m.LastUpdated()
	assert.True(t, third.Equal(first), "LastUpdated must remain stable on repeat reads")
}

// sliceRules implements domain.Iterator[GroupRule] over an in-memory slice.
type sliceRules struct{ items []domain.GroupRule }

func (s *sliceRules) Next(_ context.Context) (domain.GroupRule, bool, error) {
	if len(s.items) == 0 {
		return domain.GroupRule{}, false, nil
	}
	v := s.items[0]
	s.items = s.items[1:]
	return v, true, nil
}
func (s *sliceRules) Close() error { return nil }
