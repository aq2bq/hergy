package statefile

import (
	domainname "github.com/aq2bq/hergy/internal/domain/name"
)

// Registrations reuses parsed runs between observations. One Rex owner reads it
// serially. Operations that change a run read through Store.
type Registrations struct {
	store Store
	runs  map[domainname.TeamName]Reading
}

// Registrations begins an empty reading of the registrations in this store.
func (s Store) Registrations() *Registrations {
	return &Registrations{store: s, runs: make(map[domainname.TeamName]Reading)}
}

// Read opens this registration and decodes it only if its version changed.
func (r *Registrations) Read(team domainname.TeamName) (Reading, bool, error) {
	state, found, err := r.store.read(team, r.runs[team])
	if err != nil || !found {
		delete(r.runs, team)
	} else {
		r.runs[team] = state
	}
	return state, found, err
}

// List reads live registrations and releases observations of removed runs.
func (r *Registrations) List() ([]Reading, error) {
	runs, err := r.store.list(r.Read)
	if err == nil && len(runs) != len(r.runs) {
		live := make(map[domainname.TeamName]Reading, len(runs))
		for _, run := range runs {
			live[run.Name()] = run
		}
		r.runs = live
	}
	return runs, err
}
