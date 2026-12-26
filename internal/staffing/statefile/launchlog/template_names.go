package launchlog

import (
	domainname "github.com/aq2bq/hergy/internal/domain/name"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
)

// InstanceNamesForTemplate reads distinct instance names for the recorded template path,
// in first-launch order.
func (l Log) InstanceNamesForTemplate(path domainplace.Seen) ([]domainname.Naming, error) {
	records, err := l.Read()
	if err != nil {
		return nil, err
	}
	var names []domainname.Naming
	seen := map[string]bool{}
	for _, record := range records {
		samePath := record.TemplatePath().Compare(path.Project()) == domainplace.Same
		if !samePath && (record.TeamYAML != "" || path.String() != "") {
			continue
		}
		if record.Instance == "" || seen[record.Instance] {
			continue
		}
		seen[record.Instance] = true
		names = append(names, domainname.RunningNames(domainname.InstanceFromObservation(domainname.Observe(record.Instance))))
	}
	return names, nil
}
