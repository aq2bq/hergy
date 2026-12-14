package sessionlog

import (
	"slices"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
)

// LatestMemberSessions returns the last recorded session for each member of
// the latest run in project, keyed by herdr name. A zero ID marks a recorded
// member for whom no session reference was captured.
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
		if record.Generation == latest && !record.Worker && record.Herdr != "" && (record.Phase == Starting || record.Phase == Started) {
			members[record.Herdr] = SessionID{}
		}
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
