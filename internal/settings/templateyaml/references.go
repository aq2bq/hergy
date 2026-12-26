package templateyaml

import (
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/settings"
	"go.yaml.in/yaml/v3"
)

// ReferenceEdits finds role and profile references that a rename must
// rewrite. Only the reference fields need to decode, so other invalid settings
// do not hide references that can still be edited.
func ReferenceEdits(text string, kind domainplace.Kind, name string) ([]settings.TemplateReferenceEdit, error) {
	var raw struct {
		Members []struct{ Name, Role, Profile string }
		Workers []struct{ From, Purpose, Profile string }
	}
	if err := yaml.Unmarshal([]byte(text), &raw); err != nil {
		return nil, err
	}
	var ops []settings.TemplateReferenceEdit
	for _, member := range raw.Members {
		if kind == domainplace.Role && member.Role == name {
			ops = append(ops, settings.MemberRoleEdit{Member: member.Name, Role: ""})
		}
		if kind == domainplace.Profile && member.Profile == name {
			ops = append(ops, settings.MemberProfileEdit{Member: member.Name, Profile: ""})
		}
	}
	if kind == domainplace.Profile {
		for _, worker := range raw.Workers {
			if worker.Profile == name {
				ops = append(ops, settings.WorkerProfileEdit{From: worker.From, Purpose: worker.Purpose, Profile: ""})
			}
		}
	}
	return ops, nil
}
