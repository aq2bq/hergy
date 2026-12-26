package staffing

import (
	"strings"

	"github.com/aq2bq/hergy/internal/domain/name"
)

// LaunchNaming chooses names for a launch of the selected template.
type LaunchNaming struct {
	Template string
}

// Resolve uses the template's name when no alternate name was requested.
func (n LaunchNaming) Resolve(requested string) (string, error) {
	requested = strings.TrimSpace(requested)
	if requested == "" {
		return n.Template, nil
	}
	_, err := name.NewInstanceName(requested)
	return requested, err
}

// Alternative suggests a name that identifies the template and project.
func (n LaunchNaming) Alternative(project string) string {
	return n.Template + "-" + project
}
