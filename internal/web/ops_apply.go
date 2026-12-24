package web

import (
	"github.com/aq2bq/hergy/internal/ops"
	"github.com/aq2bq/hergy/internal/staffing"
)

// ApplyDTO converts an operation plan to the HTTP response shape.
func ApplyDTO(in ops.ApplyList) ApplyList {
	out := ApplyList{Rex: ActivityNote{OK: in.Rex.OK, Text: in.Rex.Text}, Count: in.Count, Teams: []ApplyTeam{}}
	for _, team := range in.Teams {
		row := ApplyTeam{Team: team.Team, Definition: team.Definition, Project: team.Project, ProjectName: team.ProjectName, Error: team.Error, Notes: team.Notes, Members: []ApplyMember{}}
		for _, member := range team.Members {
			changes := member.Changes
			if changes == nil {
				changes = []ops.Change{}
			}
			row.Members = append(row.Members, ApplyMember{Name: member.Name, Short: member.Short, Role: member.Role, State: member.State, How: applyHow(member.How), Changes: changes, CanApply: member.CanApply, WhyNot: member.WhyNot, ConversationLost: member.ConversationLost})
		}
		out.Teams = append(out.Teams, row)
	}
	return out
}

// applyHow projects a Staffing decision into the existing HTTP vocabulary.
func applyHow(action staffing.Action) string {
	switch action {
	case staffing.Start:
		return ApplyStart
	case staffing.Refresh:
		return ApplyRestart
	case staffing.Reprompt:
		return ApplyResend
	default:
		return ApplyCannot
	}
}
