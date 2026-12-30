package cli

import (
	"github.com/aq2bq/hergy/internal/display"
	"github.com/aq2bq/hergy/internal/domain/instructions"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
)

type jsonApplyList struct {
	Rex       jsonReadNote        `json:"rex"`
	Count     int                 `json:"count"`
	Instances []jsonApplyInstance `json:"teams"`
}

type jsonApplyInstance struct {
	Instance    string              `json:"team"`
	Template    string              `json:"definition"`
	Project     domainplace.Project `json:"project"`
	ProjectName string              `json:"project_name"`
	// Error is why the template cannot be built, in the words hergy status
	// uses. Such a team instance has no member to apply.
	Error   string            `json:"error,omitempty"`
	Notes   []string          `json:"notes"`
	Members []jsonApplyMember `json:"members"`
}

type jsonApplyMember struct {
	Name                  string                 `json:"name"`
	Short                 string                 `json:"short"`
	Role                  string                 `json:"role"`
	State                 string                 `json:"state"`
	How                   string                 `json:"how"`
	Changes               []display.ApplyChange  `json:"changes"`
	CanApply              bool                   `json:"can_apply"`
	WhyNot                string                 `json:"why_not,omitempty"`
	Instructions          *instructions.Delivery `json:"instructions,omitempty"`
	ConversationLost      bool                   `json:"conversation_lost"`
	ConversationPreserved bool                   `json:"conversation_preserved,omitempty"`
}
type jsonReadNote struct {
	OK   bool   `json:"ok"`
	Text string `json:"text"`
}

func applyPlanJSON(notes map[string][]string, selected []plannedMember, remaining []chosen) jsonApplyList {
	list := jsonApplyList{Rex: jsonReadNote{OK: true}, Instances: []jsonApplyInstance{}}
	byTeam := map[string]int{}
	add := func(member plannedMember) {
		index, ok := byTeam[member.Instance.Name.String()]
		if !ok {
			own := notes[member.Instance.Name.String()]
			if own == nil {
				own = []string{}
			}
			list.Instances = append(list.Instances, jsonApplyInstance{
				Instance: member.Instance.Name.String(), Template: member.Instance.Template,
				Project: member.Instance.Project, ProjectName: member.Instance.ProjectName,
				Notes: own, Members: []jsonApplyMember{},
			})
			index = len(list.Instances) - 1
			byTeam[member.Instance.Name.String()] = index
		}
		shown := jsonApplyMember{
			Name: member.Start.Name.String(), Short: member.Start.Short.String(), Role: member.Start.Role,
			State: member.State, How: display.ApplyHow(member.Plan.Action()), Changes: display.ApplyChanges(member.Changes),
			CanApply: member.CanApply(), WhyNot: member.WhyNot,
			ConversationLost:      member.Plan.ConversationLost(),
			ConversationPreserved: member.Plan.ConversationPreserved(),
		}
		if shown.CanApply {
			shown.Instructions = member.Start.Instructions
		}
		list.Instances[index].Members = append(list.Instances[index].Members, shown)
	}
	for _, member := range selected {
		add(member)
	}
	for _, one := range remaining {
		add(one.Member)
	}
	for i := range list.Instances {
		list.Count += len(list.Instances[i].Members)
	}
	return list
}
