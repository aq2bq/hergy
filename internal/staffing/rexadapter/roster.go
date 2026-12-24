package rexadapter

import (
	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/staffing"
)

// RosterMember holds the member settings and the invocation visible in Rex.
type RosterMember struct {
	Name         name.Seen
	Role         string
	Kind         agentkind.Kind
	Agent        Agent
	Live, Worker bool
}

// ObserveRoster combines member settings with the live invocations, preserving
// the selected member order and appending the workers visible in the team tabs.
func ObserveRoster(team name.Seen, members []staffing.MemberStart, agents []Agent, tabs []Tab) []RosterMember {
	observed := make(map[string]Agent, len(agents))
	for _, agent := range agents {
		if agent.Name.String() == "" {
			continue
		}
		if _, ok := observed[agent.Name.String()]; !ok {
			observed[agent.Name.String()] = agent
		}
	}
	roster := make([]RosterMember, 0, len(members))
	for _, member := range members {
		agent, live := observed[member.Name.String()]
		kind := agent.Kind
		if kind.IsZero() {
			kind = member.Kind
		}
		roster = append(roster, RosterMember{Name: member.Name.Observation(), Role: member.Role, Kind: kind, Agent: agent, Live: live})
	}
	for _, worker := range WorkerAgents(team, agents, tabs) {
		agent := observed[worker.Name.String()]
		roster = append(roster, RosterMember{Name: worker.Name, Kind: agent.Kind, Agent: agent, Live: true, Worker: true})
	}
	return roster
}

// WorkerAgents projects the live agents found in this team's worker tabs.
func WorkerAgents(team name.Seen, agents []Agent, tabs []Tab) []Agent {
	labels := make(map[string]name.Seen, len(tabs))
	for _, tab := range tabs {
		labels[tab.ID] = tab.Label
	}
	var out []Agent
	for _, agent := range agents {
		if agent.Name.String() == "" || agent.PaneID == "" || agent.TabID == "" {
			continue
		}
		if !name.IsWorkerTab(labels[agent.TabID], team) {
			continue
		}
		out = append(out, agent)
	}
	return out
}
