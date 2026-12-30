package web

import (
	"github.com/aq2bq/hergy/internal/app"
	"github.com/aq2bq/hergy/internal/display"
)

// ApplyDTO converts an operation plan to the HTTP response shape.
func ApplyDTO(in app.ApplyList) ApplyList {
	out := ApplyList{Rex: display.ActivityNote{OK: in.Rex.OK, Text: in.Rex.Text}, Count: in.Count, Instances: []ApplyInstance{}}
	for _, team := range in.Instances {
		row := ApplyInstance{Instance: team.Instance, Template: team.Template, Project: team.Project, ProjectName: team.ProjectName, Error: team.Error, Notes: team.Notes, Members: []ApplyMember{}}
		for _, member := range team.Members {
			changes := display.ApplyChanges(member.Changes)
			if changes == nil {
				changes = []display.ApplyChange{}
			}
			row.Members = append(row.Members, ApplyMember{Name: member.Name, Short: member.Short, Role: member.Role, State: member.State, How: display.ApplyHow(member.How), Changes: changes, CanApply: member.CanApply, WhyNot: member.WhyNot, ConversationLost: member.ConversationLost, ConversationPreserved: member.ConversationPreserved})
		}
		out.Instances = append(out.Instances, row)
	}
	return out
}
