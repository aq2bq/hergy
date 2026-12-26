package statefile

import (
	"time"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
)

// currentInstanceState reads one run without consulting history. Optional metadata
// readers leave names and times unknown when the state cannot be read.
func currentInstanceState(name domainname.InstanceName) (Reading, bool) {
	store, err := Open()
	if err != nil {
		return Reading{}, false
	}
	state, exists, err := store.Read(name)
	return state, exists && err == nil
}

func projectInstanceState(project domainplace.Project, raw string) (Reading, bool) {
	name, err := domainname.ParseInstanceName(raw)
	if err != nil {
		return Reading{}, false
	}
	state, exists := currentInstanceState(name)
	if !exists || state.location.project.Compare(project) != domainplace.Same {
		return Reading{}, false
	}
	return state, true
}

// InstanceStartedAt is the beginning of this team instance's current run in this project.
func InstanceStartedAt(projectRoot domainplace.Project, teamName string) (time.Time, bool) {
	state, exists := projectInstanceState(projectRoot, teamName)
	if !exists {
		return time.Time{}, false
	}
	at := state.model.StartedAt()
	return at, !at.IsZero()
}

// WorkerHiredAt uses only this run's hire. An unregistered worker has no time;
// the beginning of a team instance is not evidence that the worker was hired then.
func WorkerHiredAt(projectRoot domainplace.Project, teamName, agentName string) (time.Time, bool) {
	state, exists := projectInstanceState(projectRoot, teamName)
	if !exists {
		return time.Time{}, false
	}
	for _, worker := range state.model.Hires() {
		if worker.Name == agentName {
			return worker.Time, !worker.Time.IsZero()
		}
	}
	return time.Time{}, false
}
