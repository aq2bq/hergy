// Package legacyname provides the name API used by the frozen v0.17 writer.
// Remove this adapter when the frozen Staffing writer is removed (B1).
package legacyname

import "github.com/aq2bq/hergy/internal/domain/name"

// DefinitionName names the saved template in the frozen writer.
type DefinitionName = name.TemplateName

// TeamName names the running instance in the frozen writer.
type TeamName = name.InstanceName

// ParseDefinitionName reads a template name with the frozen spelling.
func ParseDefinitionName(value string) (DefinitionName, error) {
	return name.ParseTemplateName(value)
}

// ParseTeamName reads an instance name with the frozen spelling.
func ParseTeamName(value string) (TeamName, error) {
	return name.ParseInstanceName(value)
}
