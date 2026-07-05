package xray

import (
	"context"
	"sync"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/tedilabs/ota/internal/domain"
	"github.com/tedilabs/ota/internal/tui/shared"
)

// fanOutLimit bounds the per-open XRay fan-out so a user in dozens of
// groups doesn't slam the tenant's rate limit budget. Matches the
// MW-1 plan.
const fanOutLimit = 5

type spinnerTickMsg struct{}

type groupsLoadedMsg struct{ groups []domain.Group }
type groupsErrMsg struct{ err error }

type appLinksLoadedMsg struct{ links []domain.AppLink }
type appLinksErrMsg struct{ err error }

type rulesLoadedMsg struct{ rules []domain.GroupRule }
type rulesErrMsg struct{ err error }

type groupAppsLoadedMsg struct {
	groupID string
	apps    []domain.App
}
type groupAppsErrMsg struct {
	groupID string
	err     error
}

type policiesLoadedMsg struct{ policies []domain.Policy }
type policiesErrMsg struct{ err error }

type policyRulesLoadedMsg struct {
	policy domain.Policy
	rules  []domain.PolicyRule
}

// batchDoneMsg carries a pre-computed batch of messages produced by a
// fan-out fetch. tea.Batch requires each Cmd to return a single Msg —
// wrapping N results in one message lets a bounded goroutine pool
// share work without exploding into N separate Cmds.
type batchDoneMsg struct{ msgs []tea.Msg }

// deliverBatchCmd unpacks a batchDoneMsg into individual Cmds
// (Bubbletea processes them one at a time on the next Update pass).
func deliverBatch(msgs []tea.Msg) tea.Cmd {
	if len(msgs) == 0 {
		return nil
	}
	cmds := make([]tea.Cmd, len(msgs))
	for i, msg := range msgs {
		msg := msg
		cmds[i] = func() tea.Msg { return msg }
	}
	return tea.Batch(cmds...)
}

func fetchGroupsCmd(port domain.UsersPort, userID string) tea.Cmd {
	return func() tea.Msg {
		gs, err := port.ListGroups(context.Background(), userID)
		if err != nil {
			return groupsErrMsg{err: err}
		}
		return groupsLoadedMsg{groups: gs}
	}
}

func fetchAppLinksCmd(port domain.UsersPort, userID string) tea.Cmd {
	return func() tea.Msg {
		links, err := port.ListAppLinks(context.Background(), userID)
		if err != nil {
			return appLinksErrMsg{err: err}
		}
		return appLinksLoadedMsg{links: links}
	}
}

func fetchRulesCmd(port domain.GroupRulesPort) tea.Cmd {
	return func() tea.Msg {
		ctx := context.Background()
		iter, err := port.List(ctx, domain.GroupRulesQuery{Limit: 200})
		if err != nil {
			return rulesErrMsg{err: err}
		}
		defer iter.Close()
		var out []domain.GroupRule
		for {
			r, more, err := iter.Next(ctx)
			if err != nil {
				return rulesErrMsg{err: err}
			}
			if !more {
				break
			}
			out = append(out, r)
		}
		return rulesLoadedMsg{rules: out}
	}
}

// fetchGroupAppsBatchCmd fans out ListApps calls with a semaphore of
// fanOutLimit workers, then delivers all results in one batchDoneMsg
// pass. Sequential per-group fetches would be too slow for users in
// 20+ groups; unbounded parallelism would tip rate limits on the
// tenant.
func fetchGroupAppsBatchCmd(port domain.GroupsPort, groupIDs []string) tea.Cmd {
	return func() tea.Msg {
		msgs := make([]tea.Msg, len(groupIDs))
		sem := make(chan struct{}, fanOutLimit)
		var wg sync.WaitGroup
		for i, gid := range groupIDs {
			wg.Add(1)
			sem <- struct{}{}
			go func(idx int, groupID string) {
				defer wg.Done()
				defer func() { <-sem }()
				apps, err := port.ListApps(context.Background(), groupID)
				if err != nil {
					msgs[idx] = groupAppsErrMsg{groupID: groupID, err: err}
					return
				}
				msgs[idx] = groupAppsLoadedMsg{groupID: groupID, apps: apps}
			}(i, gid)
		}
		wg.Wait()
		return batchDoneMsg{msgs: msgs}
	}
}

func fetchPoliciesCmd(port domain.PoliciesPort) tea.Cmd {
	return func() tea.Msg {
		ctx := context.Background()
		var all []domain.Policy
		// Every relevant type — Okta requires the query param. Iterate
		// each RichRenderedPolicyType so the group→policy match covers
		// the common policy families operators care about. The inner
		// per-type loop is wrapped in a closure so `defer iter.Close()`
		// fires even if we return early or panic mid-iteration.
		for _, t := range domain.RichRenderedPolicyTypes() {
			if errMsg := func() tea.Msg {
				iter, err := port.List(ctx, domain.PoliciesQuery{Type: t, Limit: 200})
				if err != nil {
					return policiesErrMsg{err: err}
				}
				defer iter.Close()
				for {
					p, more, err := iter.Next(ctx)
					if err != nil {
						return policiesErrMsg{err: err}
					}
					if !more {
						return nil
					}
					all = append(all, p)
				}
			}(); errMsg != nil {
				return errMsg
			}
		}
		return policiesLoadedMsg{policies: all}
	}
}

func fetchPolicyRulesBatchCmd(port domain.PoliciesPort, policies []domain.Policy) tea.Cmd {
	return func() tea.Msg {
		msgs := make([]tea.Msg, len(policies))
		sem := make(chan struct{}, fanOutLimit)
		var wg sync.WaitGroup
		for i, p := range policies {
			wg.Add(1)
			sem <- struct{}{}
			go func(idx int, policy domain.Policy) {
				defer wg.Done()
				defer func() { <-sem }()
				rules, err := port.Rules(context.Background(), policy.ID)
				if err != nil {
					// Silent skip: a single failing policy shouldn't
					// nuke the entire branch. Deliver an empty result
					// so the group→policy projection stays consistent.
					msgs[idx] = policyRulesLoadedMsg{policy: policy}
					return
				}
				msgs[idx] = policyRulesLoadedMsg{policy: policy, rules: rules}
			}(i, p)
		}
		wg.Wait()
		return batchDoneMsg{msgs: msgs}
	}
}

// openGroupDetailCmd / openAppDetailCmd emit the shared drill-down
// messages the App Shell already routes to the Groups / Apps screens
// (mirrors internal/tui/users list.go).
func openGroupDetailCmd(id string) tea.Cmd {
	return func() tea.Msg { return shared.OpenGroupDetailMsg{ID: id} }
}

func openAppDetailCmd(id string) tea.Cmd {
	return func() tea.Msg { return shared.OpenAppDetailMsg{ID: id} }
}
