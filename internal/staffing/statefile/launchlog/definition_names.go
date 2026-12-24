package launchlog

import (
	domainname "github.com/aq2bq/hergy/internal/domain/name"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
)

// TeamNamesForDefinition reads distinct run names for the recorded definition path,
// in first-launch order.
func (l Log) TeamNamesForDefinition(path domainplace.Seen) ([]domainname.Naming, error) {
	records, err := l.Read()
	if err != nil {
		return nil, err
	}
	var names []domainname.Naming
	seen := map[string]bool{}
	for _, record := range records {
		samePath := record.DefinitionPath().Compare(path.Project()) == domainplace.Same
		if !samePath && (record.TeamYAML != "" || path.String() != "") {
			continue
		}
		if record.Team == "" || seen[record.Team] {
			continue
		}
		seen[record.Team] = true
		names = append(names, domainname.RunningNames(domainname.TeamFromObservation(domainname.Observe(record.Team))))
	}
	return names, nil
}
