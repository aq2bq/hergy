package display

import (
	"path/filepath"
	"sort"
	"strings"

	"github.com/aq2bq/hergy/internal/display/hqprogress"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"
)

// WorkspaceFrom is one workspace with the team instance in it and the team instance that last ran
// there.
func WorkspaceFrom(space staffingrex.Workspace, running hqprogress.Workspace, last string) hqprogress.Workspace {
	one := hqprogress.Workspace{ID: space.ID, Label: space.Label, Focused: space.Focused, LastInstance: last}
	one.Instance = running.Instance
	one.InstanceProject = running.InstanceProject
	return one
}

// WorkspaceChoices is the start sheet's workspaces in the order spec 5 章 gives:
// the one it last ran in, the ones starting with the project's name, the other
// free ones, and the ones with a team instance (which cannot be chosen).
func WorkspaceChoices(workspaces []staffingrex.Workspace, occupied map[string]hqprogress.Workspace, last *hqprogress.Workspace, project domainplace.Project) []HQWorkspaceChoice {
	prefix := filepath.Base(project.String())
	choices := make([]HQWorkspaceChoice, 0, len(workspaces))
	for _, space := range workspaces {
		choice := HQWorkspaceChoice{
			Workspace: hqprogress.Workspace{ID: space.ID, Label: space.Label, Focused: space.Focused},
		}
		if one, taken := occupied[space.ID]; taken {
			choice.Instance, choice.InstanceProject = one.Instance, one.InstanceProject
			choice.Why = "busy"
			choices = append(choices, choice)
			continue
		}
		choice.Selectable = true
		switch {
		case last != nil && last.ID == space.ID:
			choice.Why = "last"
		case strings.HasPrefix(space.Label, prefix):
			choice.Why = "project"
		default:
			choice.Why = "free"
		}
		choices = append(choices, choice)
	}
	rank := map[string]int{"last": 0, "project": 1, "free": 2, "busy": 3}
	sort.SliceStable(choices, func(i, j int) bool {
		if rank[choices[i].Why] != rank[choices[j].Why] {
			return rank[choices[i].Why] < rank[choices[j].Why]
		}
		return choices[i].Label < choices[j].Label
	})
	return choices
}
