package sessionlog

import (
	"slices"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
)

// LatestMemberSessions returns each member's last observed session in the
// latest run in project, or the session the member last tried to resume.
// The map is keyed by herdr name. A zero ID marks a recorded member with neither reference.
func (l Log) LatestMemberSessions(team domainname.TeamName, project domainplace.Project) (map[string]SessionID, error) {
	records, err := l.Read(team)
	if err != nil {
		return nil, err
	}
	records = slices.DeleteFunc(records, func(r Record) bool {
		return r.Project != project.String()
	})
	var latest string
	seen := make(map[string]bool)
	for _, record := range records {
		if !seen[record.Generation] {
			latest = record.Generation
			seen[latest] = true
		}
	}

	members := make(map[string]SessionID)
	for _, record := range records {
		if record.Generation != latest || record.Worker || record.Herdr == "" {
			continue
		}
		if record.Phase != Starting && record.Phase != Started {
			continue
		}
		id := SessionID{}
		if ref := record.ResumeReference; ref != nil && ref.Agent == record.Kind && ref.Kind != "" && ref.Value != "" {
			id = *ref
		}
		members[record.Herdr] = id
	}
	for _, attempt := range Attempts(records, latest) {
		if attempt.Start.Worker {
			continue
		}
		if id := lastReference(attempt.Observations); id != (SessionID{}) {
			members[attempt.Start.Herdr] = id
		}
	}
	return members, nil
}
