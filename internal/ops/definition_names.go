package ops

import (
	domainname "github.com/aq2bq/hergy/internal/domain/name"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	observedname "github.com/aq2bq/hergy/internal/ops/internal/name"
	"github.com/aq2bq/hergy/internal/settings/definitionyaml"
)

// RecordedTeamNames reads every team name this definition has been run under.
func RecordedTeamNames(def *definitionyaml.File) []domainname.Naming {
	names := []domainname.Naming{domainname.DefinitionNames(def.Name)}
	seen := map[string]bool{def.Name.String(): true}
	records, err := readLaunchRecords()
	if err != nil {
		return names
	}
	for _, record := range records {
		if (record.DefinitionPath().Compare(def.TeamYAML.Project()) != domainplace.Same && (record.TeamYAML != "" || def.TeamYAML.String() != "")) || record.Team == "" || seen[record.Team] {
			continue
		}
		seen[record.Team] = true
		names = append(names, domainname.RunningNames(domainname.TeamFromObservation(observedname.Observe(record.Team))))
	}
	return names
}
