package prompt

import (
	"strings"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/settings"
	"github.com/aq2bq/hergy/internal/settings/definitionfile"
)

// WorkerPreview selects the hiring member from a definition and builds the worker prompt.
func WorkerPreview(def *definitionfile.File, names domainname.Naming, from, purpose, worker, task string) (*Built, error) {
	member, err := hiringMember(def, purpose, from)
	if err != nil {
		return nil, err
	}
	return Worker(WorkerInput{
		Team: names.String(), Lead: names.Member(member.Name), LeadRole: member.Role,
		Purpose: purpose, Name: names.Worker(worker), Task: task,
	})
}

func hiringMember(def *definitionfile.File, purpose, from string) (*settings.MemberNode, error) {
	if def == nil || def.Graph == nil {
		return nil, i18n.Errorf("error.no_member", from)
	}
	if from != "" {
		for i := range def.Graph.Members {
			m := &def.Graph.Members[i]
			if m.Name.String() == from || domainname.DefinitionNames(def.Name).Member(m.Name) == from {
				return m, nil
			}
		}
		return nil, i18n.Errorf("error.no_member", from)
	}
	var names []string
	for _, m := range def.Graph.Members {
		for _, w := range def.Graph.Workers {
			if w.From == m.Name.String() && w.Purpose.String() == purpose {
				names = append(names, m.Name.String())
				break
			}
		}
	}
	if len(names) == 0 {
		return nil, i18n.Errorf("error.worker_prompt_none", purpose)
	}
	if len(names) == 1 {
		for i := range def.Graph.Members {
			if def.Graph.Members[i].Name.String() == names[0] {
				return &def.Graph.Members[i], nil
			}
		}
	}
	return nil, i18n.Errorf("error.from_required_many", strings.Join(names, i18n.T("list.separator")))
}
