package ops

import (
	domainname "github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/settings/definitionfile"
	"github.com/aq2bq/hergy/internal/staffing/statefile/launchlog"
)

// RecordedTeamNames reads every team name this definition has been run under.
func RecordedTeamNames(def *definitionfile.File) []domainname.Naming {
	names := []domainname.Naming{domainname.DefinitionNames(def.Name)}
	log, err := launchlog.Open()
	if err != nil {
		return names
	}
	recorded, err := log.TeamNamesForDefinition(def.TeamYAML)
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
