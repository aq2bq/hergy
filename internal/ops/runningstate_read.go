package ops

import (
	domainname "github.com/aq2bq/hergy/internal/domain/name"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
)

// currentTeamState reads one run without consulting history. Optional metadata
// readers leave names and times unknown when the state cannot be read.
func currentTeamState(name domainname.TeamName) (staffingfile.Reading, bool) {
	store, err := staffingfile.Open()
	if err != nil {
		return staffingfile.Reading{}, false
	}
	state, exists, err := store.Read(name)
	return state, exists && err == nil
}

func projectTeamState(project domainplace.Project, raw string) (staffingfile.Reading, bool) {
	name, err := domainname.ParseTeamName(raw)
	if err != nil {
		return staffingfile.Reading{}, false
	}
	state, exists := currentTeamState(name)
	if !exists || state.Launch().Project.Compare(project) != domainplace.Same {
		return staffingfile.Reading{}, false
	}
	return state, true
}
