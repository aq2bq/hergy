package app

import (
	domainname "github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/settings/templatefile"
	"github.com/aq2bq/hergy/internal/staffing/statefile/launchlog"
)

// RecordedTeamNames reads every team name this definition has been run under.
func RecordedTeamNames(def *templatefile.File) []domainname.Naming {
	names := []domainname.Naming{domainname.TemplateNames(def.Name)}
	log, err := launchlog.Open()
	if err != nil {
		return names
	}
	recorded, err := log.TeamNamesForTemplate(def.TeamYAML)
	if err != nil {
		return names
	}
	for _, name := range recorded {
		if name.String() != def.Name.String() {
			names = append(names, name)
		}
	}
	return names
}
