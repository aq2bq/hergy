package launchlog

import (
	"encoding/json"

	domainplace "github.com/aq2bq/hergy/internal/domain/place"
)

// UnmarshalJSON preserves the original paths and label, and resolves the paths
// once for the readers that compare launches by project or definition.
func (r *Record) UnmarshalJSON(raw []byte) error {
	type plain Record
	var record plain
	if err := json.Unmarshal(raw, &record); err != nil {
		return err
	}
	*r = Record(record)
	r.resolvePaths()
	return nil
}

func (r *Record) resolvePaths() {
	r.projectPath, _ = domainplace.NewProject(r.Project)
	r.definitionPath, _ = domainplace.NewProject(r.TeamYAML)
}

// ProjectPath is the resolved launch project known when this record was read.
func (r Record) ProjectPath() domainplace.Project { return r.projectPath }

// DefinitionPath is the resolved team.yaml known when this record was read.
func (r Record) DefinitionPath() domainplace.Project { return r.definitionPath }
