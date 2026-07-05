// Package xray renders MW-1: a compact dependency tree for a single
// user showing everything that reaches them — the Groups they belong
// to, the Group Rules that target those groups, the Apps assigned to
// those groups, plus any Apps assigned to the user directly.
//
// Focused on read-only inspection: one fetch pass on open, no auto-
// refresh tick. Policies matching is opt-in (`P`) because computing
// "which policies reference which group" needs to enumerate every
// policy's rules and is prohibitively expensive on large tenants.
package xray

import (
	"log/slog"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/tedilabs/ota/internal/clock"
	"github.com/tedilabs/ota/internal/domain"
	"github.com/tedilabs/ota/internal/tui/shared"
)

// Deps bundles the ports the XRay Model needs. All ports are required
// for a real fetch; nil ports render the corresponding branch as an
// "unavailable" placeholder rather than crashing (chrome / smoke tests
// often wire only the ports they care about).
type Deps struct {
	User           domain.User
	UsersPort      domain.UsersPort
	GroupsPort     domain.GroupsPort
	GroupRulesPort domain.GroupRulesPort
	PoliciesPort   domain.PoliciesPort
	Clock          clock.Clock
	Logger         *slog.Logger
	Width          int
	Height         int
}

// branchState classifies the async fetch state of one XRay branch.
type branchState int

const (
	branchIdle branchState = iota
	branchLoading
	branchLoaded
	branchErrored
)

// nodeKind classifies each row in the flattened tree — drives the
// Enter drill-down dispatcher and the row rendering.
type nodeKind int

const (
	nodeText nodeKind = iota
	nodeSection
	nodeGroup
	nodeGroupApp
	nodeGroupRule
	nodeGroupPolicy
	nodeDirectApp
)

// node is a single visible row in the flattened tree. Focusable rows
// have a non-empty ID so Enter can drill into the matching resource.
type node struct {
	kind      nodeKind
	label     string
	id        string // resource ID for drill-down (empty for headers / text)
	indent    int
	focusable bool
}

// Model is the SCR-MW1 XRay screen.
type Model struct {
	deps         Deps
	user         domain.User
	width        int
	height       int
	cursor       int
	nodes        []node
	spinnerFrame int
	// lastUpdated is stamped exactly once — the first time every branch
	// settles — so the chrome's "updated HH:MM:SS" divider doesn't tick
	// forward on every render. Cleared to the zero value on refresh.
	lastUpdated time.Time

	// Groups branch (UsersPort.ListGroups).
	groupsState branchState
	groups      []domain.Group
	groupsErr   error

	// Direct app links branch (UsersPort.ListAppLinks).
	appLinksState branchState
	appLinks      []domain.AppLink
	appLinksErr   error

	// Group rules — fetched once, filtered client-side per group.
	rulesState branchState
	rules      []domain.GroupRule
	rulesErr   error

	// Per-group apps — fanned out with a bounded semaphore in the Cmd.
	groupApps      map[string][]domain.App
	groupAppsErr   map[string]error
	groupAppsState map[string]branchState

	// Policies branch is opt-in. `P` triggers fetch + client-side match
	// against each group's ID inside the policy rule expressions.
	policiesState branchState
	policies      []domain.Policy
	policiesErr   error
	// groupPolicies is a per-group projection of policies.PolicyRules
	// whose target ids include the group.
	groupPolicies map[string][]policyRef
	// policiesRequested guards the `P` key so a second press doesn't
	// re-fire the fetch while it's in flight.
	policiesRequested bool
}

// policyRef is the flattened (policyID, label) pair the XRay tree
// surfaces per group — kept small so the render stays cheap.
type policyRef struct {
	ID    string
	Label string // e.g., "OKTA_SIGN_ON/Default"
}

// New constructs the XRay Model with the supplied Deps.
func New(deps Deps) Model {
	m := Model{
		deps:           deps,
		user:           deps.User,
		width:          deps.Width,
		height:         deps.Height,
		groupApps:      map[string][]domain.App{},
		groupAppsErr:   map[string]error{},
		groupAppsState: map[string]branchState{},
		groupPolicies:  map[string][]policyRef{},
	}
	if deps.UsersPort != nil {
		m.groupsState = branchLoading
		m.appLinksState = branchLoading
	}
	if deps.GroupRulesPort != nil {
		m.rulesState = branchLoading
	}
	m.rebuildTree()
	return m
}

// Init fires the initial parallel fetches per the MW-1 plan.
func (m Model) Init() tea.Cmd {
	if m.user.ID == "" {
		return nil
	}
	var cmds []tea.Cmd
	if m.deps.UsersPort != nil {
		cmds = append(cmds,
			fetchGroupsCmd(m.deps.UsersPort, m.user.ID),
			fetchAppLinksCmd(m.deps.UsersPort, m.user.ID),
		)
	}
	if m.deps.GroupRulesPort != nil {
		cmds = append(cmds, fetchRulesCmd(m.deps.GroupRulesPort))
	}
	cmds = append(cmds, shared.ScheduleSpinnerTickCmd(spinnerTickMsg{}))
	if len(cmds) == 0 {
		return nil
	}
	return tea.Batch(cmds...)
}

// User returns the target user — exported so the App Shell / tests
// can assert who the tree is scoped to.
func (m Model) User() domain.User { return m.user }

// Update routes the incoming message. Ports write back via typed
// *LoadedMsg / *ErrMsg pairs; keys drive the cursor + Enter drilldown.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		return m, nil
	case spinnerTickMsg:
		if m.everyBranchDone() {
			return m, nil
		}
		m.spinnerFrame++
		return m, shared.ScheduleSpinnerTickCmd(spinnerTickMsg{})
	case groupsLoadedMsg:
		m.groupsState = branchLoaded
		m.groups = msg.groups
		m.groupsErr = nil
		return m.afterGroupsLoaded()
	case groupsErrMsg:
		m.groupsState = branchErrored
		m.groupsErr = msg.err
		m.rebuildTree()
		return m, nil
	case appLinksLoadedMsg:
		m.appLinksState = branchLoaded
		m.appLinks = msg.links
		m.appLinksErr = nil
		m.rebuildTree()
		return m, nil
	case appLinksErrMsg:
		m.appLinksState = branchErrored
		m.appLinksErr = msg.err
		m.rebuildTree()
		return m, nil
	case rulesLoadedMsg:
		m.rulesState = branchLoaded
		m.rules = msg.rules
		m.rulesErr = nil
		m.rebuildTree()
		return m, nil
	case rulesErrMsg:
		m.rulesState = branchErrored
		m.rulesErr = msg.err
		m.rebuildTree()
		return m, nil
	case groupAppsLoadedMsg:
		if msg.groupID != "" {
			m.groupAppsState[msg.groupID] = branchLoaded
			m.groupApps[msg.groupID] = msg.apps
			delete(m.groupAppsErr, msg.groupID)
		}
		m.rebuildTree()
		return m, nil
	case groupAppsErrMsg:
		m.groupAppsState[msg.groupID] = branchErrored
		m.groupAppsErr[msg.groupID] = msg.err
		m.rebuildTree()
		return m, nil
	case policiesLoadedMsg:
		m.policiesState = branchLoaded
		m.policies = msg.policies
		m.policiesErr = nil
		return m.afterPoliciesLoaded()
	case policiesErrMsg:
		m.policiesState = branchErrored
		m.policiesErr = msg.err
		m.rebuildTree()
		return m, nil
	case policyRulesLoadedMsg:
		m.applyPolicyRules(msg.policy, msg.rules)
		m.rebuildTree()
		return m, nil
	case batchDoneMsg:
		// Fan-out results arrive as one message carrying N per-item
		// messages. Deliver them one at a time via the returned Cmd so
		// each triggers a normal Update pass (rebuildTree runs once
		// per item, but the state carries forward correctly).
		return m, deliverBatch(msg.msgs)
	case shared.RefreshScreenMsg:
		return m.refresh()
	case tea.KeyMsg:
		return m.handleKey(msg)
	}
	return m, nil
}

func (m Model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.Type {
	case tea.KeyCtrlC:
		return m, tea.Quit
	case tea.KeyEnter:
		return m, m.drillDown()
	}
	if msg.Type != tea.KeyRunes {
		return m, nil
	}
	switch string(msg.Runes) {
	case "j":
		m.moveCursor(1)
	case "k":
		m.moveCursor(-1)
	case "g":
		m.cursor = m.firstFocusable()
	case "G":
		m.cursor = m.lastFocusable()
	case "R":
		return m.refresh()
	case "P":
		if !m.policiesRequested && m.deps.PoliciesPort != nil {
			m.policiesRequested = true
			m.policiesState = branchLoading
			m.rebuildTree()
			return m, fetchPoliciesCmd(m.deps.PoliciesPort)
		}
	}
	return m, nil
}

func (m *Model) moveCursor(delta int) {
	if len(m.nodes) == 0 {
		return
	}
	step := 1
	if delta < 0 {
		step = -1
	}
	// Walk in the sign direction, land on the next focusable row.
	// Wraps once so `k` from top → bottom and vice versa.
	for i := 0; i < len(m.nodes); i++ {
		m.cursor = (m.cursor + step + len(m.nodes)) % len(m.nodes)
		if m.nodes[m.cursor].focusable {
			return
		}
	}
}

func (m Model) firstFocusable() int {
	for i, n := range m.nodes {
		if n.focusable {
			return i
		}
	}
	return 0
}

func (m Model) lastFocusable() int {
	for i := len(m.nodes) - 1; i >= 0; i-- {
		if m.nodes[i].focusable {
			return i
		}
	}
	return len(m.nodes) - 1
}

// drillDown emits the correct shared.Open*DetailMsg for the focused
// node's kind. No-op when the cursor is on a header / text row.
func (m Model) drillDown() tea.Cmd {
	if m.cursor < 0 || m.cursor >= len(m.nodes) {
		return nil
	}
	n := m.nodes[m.cursor]
	if !n.focusable || n.id == "" {
		return nil
	}
	switch n.kind {
	case nodeGroup:
		return openGroupDetailCmd(n.id)
	case nodeGroupApp, nodeDirectApp:
		return openAppDetailCmd(n.id)
	case nodeGroupRule:
		// No dedicated open-rule-detail msg exists; fall back to the
		// Group Rules screen root — issue #171 didn't include a
		// rule-detail drill-down yet.
		return nil
	case nodeGroupPolicy:
		// Same story — Policy detail drill-down msg was never added.
		return nil
	}
	return nil
}

// afterGroupsLoaded triggers the fan-out of per-group Apps fetches
// (bounded by fetchGroupAppsBatch's semaphore) once the top-level
// group list resolves.
func (m Model) afterGroupsLoaded() (tea.Model, tea.Cmd) {
	m.rebuildTree()
	if m.deps.GroupsPort == nil || len(m.groups) == 0 {
		return m, nil
	}
	ids := make([]string, 0, len(m.groups))
	for _, g := range m.groups {
		if _, done := m.groupAppsState[g.ID]; done {
			continue
		}
		m.groupAppsState[g.ID] = branchLoading
		ids = append(ids, g.ID)
	}
	m.rebuildTree()
	if len(ids) == 0 {
		return m, nil
	}
	return m, fetchGroupAppsBatchCmd(m.deps.GroupsPort, ids)
}

// afterPoliciesLoaded fans out per-policy rule fetches so the client
// can match which policies reference each group. Bounded by the same
// semaphore as group apps.
func (m Model) afterPoliciesLoaded() (tea.Model, tea.Cmd) {
	m.rebuildTree()
	if m.deps.PoliciesPort == nil || len(m.policies) == 0 {
		return m, nil
	}
	return m, fetchPolicyRulesBatchCmd(m.deps.PoliciesPort, m.policies)
}

// applyPolicyRules records which of the user's groups the policy's
// rules reference. Called once per policy after its rules load; the
// group→policy projection drives the "Policies referencing" row.
func (m *Model) applyPolicyRules(policy domain.Policy, rules []domain.PolicyRule) {
	if len(rules) == 0 || len(m.groups) == 0 {
		return
	}
	// Match by scanning each rule's raw JSON for the group IDs. Okta
	// policy rule condition schema varies across policy types (Access
	// vs Sign-On vs MFA-Enroll); the ID substring check is a robust
	// lowest-common-denominator that catches both `people.groups.include`
	// arrays and the older top-level group id lists.
	haystack := strings.Builder{}
	for _, r := range rules {
		haystack.Write(r.Raw)
	}
	body := haystack.String()
	label := string(policy.Type) + "/" + policy.Name
	for _, g := range m.groups {
		if g.ID == "" || !strings.Contains(body, g.ID) {
			continue
		}
		m.groupPolicies[g.ID] = append(m.groupPolicies[g.ID], policyRef{
			ID:    policy.ID,
			Label: label,
		})
	}
}

// refresh clears all cached branch state and re-fires the initial
// fetches. Called by R and by shared.RefreshScreenMsg.
func (m Model) refresh() (tea.Model, tea.Cmd) {
	// Reset every branch; keep policiesRequested false so the operator
	// has to opt back in with `P`.
	m.groupsState = branchIdle
	m.groups = nil
	m.groupsErr = nil
	m.appLinksState = branchIdle
	m.appLinks = nil
	m.appLinksErr = nil
	m.rulesState = branchIdle
	m.rules = nil
	m.rulesErr = nil
	m.groupApps = map[string][]domain.App{}
	m.groupAppsErr = map[string]error{}
	m.groupAppsState = map[string]branchState{}
	m.policiesState = branchIdle
	m.policies = nil
	m.policiesErr = nil
	m.policiesRequested = false
	m.groupPolicies = map[string][]policyRef{}
	// Clear the timestamp too — rebuildTree re-stamps once branches settle.
	m.lastUpdated = time.Time{}
	if m.deps.UsersPort != nil {
		m.groupsState = branchLoading
		m.appLinksState = branchLoading
	}
	if m.deps.GroupRulesPort != nil {
		m.rulesState = branchLoading
	}
	m.rebuildTree()
	return m, m.Init()
}

// everyBranchDone reports whether every fetch has landed (loaded /
// errored / idle-because-port-nil). Drives the spinner tick's
// reschedule check so we stop the timer once there's nothing to
// animate.
func (m Model) everyBranchDone() bool {
	states := []branchState{m.groupsState, m.appLinksState, m.rulesState, m.policiesState}
	for _, s := range states {
		if s == branchLoading {
			return false
		}
	}
	for _, s := range m.groupAppsState {
		if s == branchLoading {
			return false
		}
	}
	return true
}

// rebuildTree recomputes the flattened node slice from the current
// fetch state. Called after every state transition so View can walk a
// pre-computed slice. Also stamps m.lastUpdated the first time every
// branch is done — a stable "as-of" timestamp for the chrome divider.
func (m *Model) rebuildTree() {
	if m.lastUpdated.IsZero() && m.everyBranchDone() {
		m.lastUpdated = m.now()
	}
	nodes := make([]node, 0, 32)
	// Groups branch header.
	groupsLabel := "Groups"
	switch m.groupsState {
	case branchLoaded:
		groupsLabel = "Groups (" + strconv.Itoa(len(m.groups)) + ")"
	case branchErrored:
		groupsLabel = "Groups (error)"
	case branchLoading:
		groupsLabel = "Groups (loading…)"
	}
	nodes = append(nodes, node{kind: nodeSection, label: groupsLabel, indent: 0})

	switch m.groupsState {
	case branchLoading, branchIdle:
		nodes = append(nodes, node{kind: nodeText, label: "loading…", indent: 1})
	case branchErrored:
		nodes = append(nodes, node{kind: nodeText, label: "fetch failed: " + errShort(m.groupsErr), indent: 1})
	case branchLoaded:
		if len(m.groups) == 0 {
			nodes = append(nodes, node{kind: nodeText, label: "no dependencies", indent: 1})
		}
		for _, g := range m.groups {
			appCount := "…"
			if s := m.groupAppsState[g.ID]; s == branchLoaded {
				appCount = strconv.Itoa(len(m.groupApps[g.ID]))
			} else if s == branchErrored {
				appCount = "err"
			}
			nodes = append(nodes, node{
				kind:      nodeGroup,
				label:     g.Profile.Name + " (" + string(g.Type) + ") [" + appCount + " apps]",
				id:        g.ID,
				indent:    1,
				focusable: true,
			})
			// Rules targeting this group.
			nodes = append(nodes, m.rulesSubtreeFor(g)...)
			// Policies referencing this group — opt-in.
			nodes = append(nodes, m.policiesSubtreeFor(g)...)
			// Apps assigned via this group.
			nodes = append(nodes, m.appsSubtreeFor(g)...)
		}
	}

	// Direct app assignments branch.
	directLabel := "Direct app assignments"
	if m.appLinksState == branchLoaded {
		directLabel = "Direct app assignments (" + strconv.Itoa(len(m.appLinks)) + ")"
	}
	nodes = append(nodes, node{kind: nodeSection, label: directLabel, indent: 0})
	switch m.appLinksState {
	case branchLoading, branchIdle:
		nodes = append(nodes, node{kind: nodeText, label: "loading…", indent: 1})
	case branchErrored:
		nodes = append(nodes, node{kind: nodeText, label: "fetch failed: " + errShort(m.appLinksErr), indent: 1})
	case branchLoaded:
		if len(m.appLinks) == 0 {
			nodes = append(nodes, node{kind: nodeText, label: "no direct app assignments", indent: 1})
		}
		for _, a := range m.appLinks {
			label := a.Label
			if label == "" {
				label = a.AppName
			}
			nodes = append(nodes, node{
				kind:      nodeDirectApp,
				label:     label,
				id:        a.ID,
				indent:    1,
				focusable: true,
			})
		}
	}
	m.nodes = nodes
	m.clampCursor()
}

func (m Model) rulesSubtreeFor(g domain.Group) []node {
	label := "Rules targeting: "
	var matched []domain.GroupRule
	switch m.rulesState {
	case branchLoading, branchIdle:
		return []node{{kind: nodeText, label: label + "loading…", indent: 2}}
	case branchErrored:
		return []node{{kind: nodeText, label: label + "error", indent: 2}}
	}
	for _, r := range m.rules {
		for _, tgt := range r.TargetGroupIDs {
			if tgt == g.ID {
				matched = append(matched, r)
				break
			}
		}
	}
	if len(matched) == 0 {
		return []node{{kind: nodeText, label: label + "[None]", indent: 2}}
	}
	out := make([]node, 0, len(matched)+1)
	out = append(out, node{kind: nodeText, label: label + strconv.Itoa(len(matched)), indent: 2})
	for _, r := range matched {
		out = append(out, node{
			kind:      nodeGroupRule,
			label:     r.Name + " (" + string(r.Status) + ")",
			id:        r.ID,
			indent:    3,
			focusable: true,
		})
	}
	return out
}

func (m Model) policiesSubtreeFor(g domain.Group) []node {
	label := "Policies referencing: "
	switch m.policiesState {
	case branchIdle:
		if m.deps.PoliciesPort == nil {
			return []node{{kind: nodeText, label: label + "unavailable", indent: 2}}
		}
		return []node{{kind: nodeText, label: label + "press P to load", indent: 2}}
	case branchLoading:
		return []node{{kind: nodeText, label: label + "loading…", indent: 2}}
	case branchErrored:
		return []node{{kind: nodeText, label: label + "error", indent: 2}}
	}
	refs := m.groupPolicies[g.ID]
	if len(refs) == 0 {
		return []node{{kind: nodeText, label: label + "[None]", indent: 2}}
	}
	out := make([]node, 0, len(refs)+1)
	out = append(out, node{kind: nodeText, label: label + strconv.Itoa(len(refs)), indent: 2})
	for _, p := range refs {
		out = append(out, node{
			kind:      nodeGroupPolicy,
			label:     p.Label,
			id:        p.ID,
			indent:    3,
			focusable: true,
		})
	}
	return out
}

func (m Model) appsSubtreeFor(g domain.Group) []node {
	label := "Apps: "
	switch m.groupAppsState[g.ID] {
	case branchIdle, branchLoading:
		return []node{{kind: nodeText, label: label + "loading…", indent: 2}}
	case branchErrored:
		return []node{{kind: nodeText, label: label + "error", indent: 2}}
	}
	apps := m.groupApps[g.ID]
	if len(apps) == 0 {
		return []node{{kind: nodeText, label: label + "[None]", indent: 2}}
	}
	// Always emit the summary line so the tree stays compact; then
	// expand a focusable row per app.
	out := make([]node, 0, len(apps)+1)
	out = append(out, node{kind: nodeText, label: label + strconv.Itoa(len(apps)), indent: 2})
	for _, a := range apps {
		lbl := a.Label
		if lbl == "" {
			lbl = a.Name
		}
		out = append(out, node{
			kind:      nodeGroupApp,
			label:     lbl,
			id:        a.ID,
			indent:    3,
			focusable: true,
		})
	}
	return out
}

func (m *Model) clampCursor() {
	if len(m.nodes) == 0 {
		m.cursor = 0
		return
	}
	if m.cursor < 0 {
		m.cursor = 0
	}
	if m.cursor >= len(m.nodes) {
		m.cursor = len(m.nodes) - 1
	}
	// If the current row isn't focusable, walk forward to the next
	// focusable row — keeps the cursor landing somewhere useful after
	// a rebuild (e.g., fresh loading→loaded transition).
	if !m.nodes[m.cursor].focusable {
		for i := m.cursor; i < len(m.nodes); i++ {
			if m.nodes[i].focusable {
				m.cursor = i
				return
			}
		}
		for i := m.cursor - 1; i >= 0; i-- {
			if m.nodes[i].focusable {
				m.cursor = i
				return
			}
		}
	}
}

// View renders the header + tree body + footer.
func (m Model) View() string {
	tk := activeTokens()
	var b strings.Builder
	b.WriteString(m.header(tk))
	b.WriteByte('\n')
	// Fetch state summary line.
	if !m.everyBranchDone() {
		b.WriteString(tk.Muted.Render("  " + shared.SpinnerFrame(m.spinnerFrame) + " fetching dependencies…"))
		b.WriteByte('\n')
	}
	for i, n := range m.nodes {
		row := m.renderNode(n, tk)
		if i == m.cursor && n.focusable {
			row = tk.RowCursor.Render(row)
		}
		b.WriteString(row)
		b.WriteByte('\n')
	}
	b.WriteString(tk.Muted.Render("  j/k navigate · Enter drill into resource · P load policies · R refresh · Esc back"))
	return b.String()
}

func (m Model) header(tk shared.Tokens) string {
	login := m.user.Profile.Login
	if login == "" {
		login = m.user.ID
	}
	status := string(m.user.Status)
	if status == "" {
		status = "?"
	}
	title := tk.Header.Render("XRay") + tk.Muted.Render(" · ") + tk.Accent.Render(login) +
		" " + tk.Muted.Render("("+status+")")
	return title
}

func (m Model) renderNode(n node, tk shared.Tokens) string {
	prefix := strings.Repeat("  ", n.indent)
	// Simple tree glyph — a subtle "├─" bullet on focusable rows,
	// muted "└─" style on text rows. Uses ASCII fallback for
	// monochrome / testfx-stripped output so goldens don't drift on
	// glyph-width quirks.
	glyph := ""
	switch n.kind {
	case nodeSection:
		return tk.Header.Render(prefix + "▸ " + n.label)
	case nodeGroup, nodeGroupApp, nodeDirectApp, nodeGroupRule, nodeGroupPolicy:
		glyph = "· "
	default:
		glyph = "  "
	}
	body := prefix + glyph + n.label
	if n.focusable {
		return body
	}
	return tk.Muted.Render(body)
}

// EscapeWillAct implements app.EscapeOpStater — Esc always has meaning
// on the XRay screen (walks back via the nav stack in the App Shell).
func (m Model) EscapeWillAct() bool { return true }

// StatusBadges — nothing screen-specific to publish today.
func (m Model) StatusBadges() []shared.ChromeBadge { return nil }

// Count implements app.Counter with (focusable, total) so the chrome
// upper divider stamps a helpful "N of M" alongside the resource label.
func (m Model) Count() (visible, total int) {
	focusable := 0
	for _, n := range m.nodes {
		if n.focusable {
			focusable++
		}
	}
	return focusable, len(m.nodes)
}

// Fetching implements app.FetchingStater — glyph in the chrome fires
// while any branch is still in-flight.
func (m Model) Fetching() bool { return !m.everyBranchDone() }

// LastUpdated satisfies app.LastUpdatedStater. Returns the stable
// timestamp stamped by rebuildTree the first time all branches settled;
// zero until then. Refresh clears it back to zero.
func (m Model) LastUpdated() time.Time { return m.lastUpdated }

// now reads the current time — via the injected Clock when present so
// tests can pin it, otherwise the wall clock.
func (m Model) now() time.Time {
	if m.deps.Clock != nil {
		return m.deps.Clock.Now()
	}
	return time.Now()
}

func errShort(err error) string {
	if err == nil {
		return ""
	}
	s := err.Error()
	if len(s) <= 80 {
		return s
	}
	// Slice by runes so a multi-byte UTF-8 char never gets chopped in
	// the middle. Only convert when we actually have to shorten.
	runes := []rune(s)
	if len(runes) <= 80 {
		return s
	}
	return string(runes[:77]) + "…"
}

func activeTokens() shared.Tokens {
	if shared.MonochromeEnabled() {
		return shared.Monochrome()
	}
	return shared.Dark()
}

var _ tea.Model = Model{}
