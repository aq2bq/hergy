package app

import (
	domainname "github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/settings/templatefile"
	"github.com/aq2bq/hergy/internal/staffing/statefile/launchlog"
)

// RecordedInstanceNames reads every team instance name this template has been run under.
func RecordedInstanceNames(def *templatefile.File) []domainname.Naming {
	names := []domainname.Naming{domainname.TemplateNames(def.Name)}
	log, err := launchlog.Open()
	if err != nil {
		return names
	}
	recorded, err := log.InstanceNamesForTemplate(def.TeamYAML)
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
