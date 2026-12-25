package rexadapter

import "github.com/aq2bq/hergy/internal/staffing"

// StatusRow pairs Staffing's roster decision with the corresponding Rex report.
type StatusRow struct {
	staffing.StatusMember
	Agent Agent
}

// ObserveStatusRows adapts a Rex inventory to Staffing's status roster.
func ObserveStatusRows(launch *staffing.Launch, members []staffing.MemberStart, agents []Agent) []StatusRow {
	observed := make([]staffing.StatusAgent, len(agents))
	for i, agent := range agents {
		observed[i] = staffing.StatusAgent{Label: agent.Name.String(), Pane: staffing.PaneRef(agent.PaneID), Kind: agent.Kind}
	}
	roster := launch.StatusRoster(members, observed)
	rows := make([]StatusRow, len(roster))
	for i, member := range roster {
		rows[i].StatusMember = member
		if member.Live {
			rows[i].Agent = agents[member.Observation]
		}
	}
	return rows
}
