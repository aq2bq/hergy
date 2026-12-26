package launchlog

import (
	"slices"

	domainplace "github.com/aq2bq/hergy/internal/domain/place"
)

// Projects collects project candidates and their latest workspace launch.
func Projects(records []Record) ([]domainplace.Project, map[domainplace.Project]Record) {
	seen := make(map[domainplace.Project]bool)
	last := make(map[domainplace.Project]Record)
	var candidates []domainplace.Project
	for _, record := range slices.Backward(records) {
		project := record.ProjectPath()
		if project.IsZero() {
			continue
		}
		if !seen[project] {
			seen[project] = true
			candidates = append(candidates, project)
		}
		if _, ok := last[project]; !ok && record.StartedInWorkspace() {
			last[project] = record
		}
	}
	return candidates, last
}

// LastInstancesByWorkspace is the newest team instance each workspace label appears with in
// the launch record.
func LastInstancesByWorkspace(records []Record) map[string]string {
	out := map[string]string{}
	for _, record := range records {
		if record.StartedInWorkspace() && record.Instance != "" {
			out[record.Workspace] = record.Instance
		}
	}
	return out
}
