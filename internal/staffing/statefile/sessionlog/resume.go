package sessionlog

import (
	"maps"
	"slices"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/staffing"
)

// ResumeHistory carries the latest run's selection and recorded alternatives.
type ResumeHistory struct {
	Latest   map[string]SessionID
	Previous map[string][]SessionID
}

// LatestMemberSessions returns the references used when resuming the latest run.
func (l Log) LatestMemberSessions(team domainname.TeamName, project domainplace.Project) (map[string]SessionID, error) {
	history, err := l.ResumeSessions(team, project)
	return history.Latest, err
}

// ResumeSessions reads one project's history. An interrupted resume retains
// every selection made before boot, even for members it did not reach.
func (l Log) ResumeSessions(team domainname.TeamName, project domainplace.Project) (ResumeHistory, error) {
	records, err := l.Read(team)
	if err != nil {
		return ResumeHistory{}, err
	}
	records = slices.DeleteFunc(records, func(r Record) bool { return r.Project != project.String() })
	latest := ""
	seen := make(map[string]bool)
	for _, record := range records {
		if !seen[record.Generation] {
			latest = record.Generation
			seen[latest] = true
		}
	}
	h := ResumeHistory{Latest: latestSessions(records, latest), Previous: make(map[string][]SessionID)}
	for _, record := range slices.Backward(records) {
		if record.Worker {
			continue
		}
		if id, valid := record.SessionID(); valid {
			h.Previous[record.Agent] = append(h.Previous[record.Agent], id)
		}
		if ref := record.ResumeReference; validResumeRef(ref, record.Kind) {
			h.Previous[record.Agent] = append(h.Previous[record.Agent], *ref)
		}
		for member, ref := range record.PlannedResume {
			h.Previous[member] = append(h.Previous[member], ref)
		}
	}
	return h, nil
}

func latestSessions(records []Record, latest string) map[string]SessionID {
	members := make(map[string]SessionID)
	var planned map[string]SessionID
	var completed bool
	for _, record := range records {
		if record.Generation != latest || record.Worker {
			continue
		}
		switch record.Phase {
		case Began:
			planned = record.PlannedResume
		case Booted:
			completed = true
		case Starting, Started:
			if record.Agent == "" {
				continue
			}
			ref := SessionID{}
			if validResumeRef(record.ResumeReference, record.Kind) {
				ref = *record.ResumeReference
			}
			members[record.Agent] = ref
		case Observed, Gone, Closing, CloseFailed:
			// Attempts pairs observations with the start that owns them.
		}
	}
	for _, attempt := range Attempts(records, latest) {
		if attempt.Start.Worker {
			continue
		}
		if id := lastReference(attempt.Observations); id != (SessionID{}) {
			members[attempt.Start.Agent] = id
		}
	}
	if !completed {
		maps.Copy(members, planned)
	} else {
		for name, id := range planned {
			if _, recorded := members[name]; !recorded {
				members[name] = id
			}
		}
	}
	return members
}

func validResumeRef(ref *SessionID, kind string) bool {
	return ref != nil && ref.Agent == kind && ref.Kind != "" && ref.Value != ""
}

// ConversationKeys projects saved native references to Staffing's choices.
func ConversationKeys(saved []SessionID) []staffing.ConversationKey {
	keys := make([]staffing.ConversationKey, len(saved))
	for i, id := range saved {
		keys[i] = staffing.ConversationKey(id)
	}
	return keys
}
