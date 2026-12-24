package rexadapter

import (
	"slices"
	"strings"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/staffing"
)

// StatusRow holds the member settings and the invocation visible in Rex.
type StatusRow struct {
	Name         name.Seen
	Role         string
	Kind         agentkind.Kind
	Agent        Agent
	Live, Worker bool
}

// ObserveStatusRows combines the definition's members, current invocations and
// registered hires, preserving definition order and appending workers last.
func ObserveStatusRows(launch *staffing.Launch, members []staffing.MemberStart, agents []Agent) []StatusRow {
	live := make(map[string]Agent, len(agents))
	for _, agent := range agents {
		if current, ok := launch.Agent(agent.Name.String()); ok && current.Ref.Pane == staffing.PaneRef(agent.PaneID) {
			live[agent.Name.String()] = agent
		}
	}
	seen := make(map[string]bool, len(members))
	roster := make([]StatusRow, 0, len(members))
	add := func(label name.Seen, role string, kind agentkind.Kind, worker bool) {
		if seen[label.String()] {
			return
		}
		seen[label.String()] = true
		agent, observed := live[label.String()]
		if !agent.Kind.IsZero() {
			kind = agent.Kind
		}
		roster = append(roster, StatusRow{Name: label, Role: role, Kind: kind, Agent: agent, Live: observed, Worker: worker})
	}
	for _, member := range members {
		add(member.Name.Observation(), member.Role, member.Kind, false)
	}
	invocations := launch.Invocations()
	slices.SortFunc(invocations, func(a, b staffing.Invocation) int { return strings.Compare(a.Label, b.Label) })
	for _, invocation := range invocations {
		if _, hired := launch.HiredWorker(invocation.Label); !hired && !invocation.Kind.IsZero() {
			add(name.Observe(invocation.Label), "", invocation.Kind, false)
		}
	}
	for _, hire := range launch.Hires() {
		invocation, _ := launch.Invocation(hire.Name)
		add(name.Observe(hire.Name), "", invocation.Kind, true)
	}
	return roster
}
