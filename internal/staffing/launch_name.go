package staffing

import (
	"strings"

	"github.com/aq2bq/hergy/internal/domain/name"
)

// LaunchNaming chooses names for a launch of the selected definition.
type LaunchNaming struct {
	Definition string
}

// Resolve uses the definition's name when no alternate name was requested.
func (n LaunchNaming) Resolve(requested string) (string, error) {
	requested = strings.TrimSpace(requested)
	if requested == "" {
		return n.Definition, nil
	}
	_, err := name.NewTeamName(requested)
	return requested, err
}

// Alternative suggests a name that identifies the definition and project.
func (n LaunchNaming) Alternative(project string) string {
	return n.Definition + "-" + project
}
