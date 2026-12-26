package statefile

import (
	domainname "github.com/aq2bq/hergy/internal/domain/name"
)

// Registrations reuses parsed runs between observations. One Rex owner reads it
// serially. Operations that change a run read through Store.
type Registrations struct {
	store Store
	runs  map[domainname.InstanceName]Reading
}

// Registrations begins an empty reading of the registrations in this store.
func (s Store) Registrations() *Registrations {
	return &Registrations{store: s, runs: make(map[domainname.InstanceName]Reading)}
}

// Read opens this registration and decodes it only if its version changed.
func (r *Registrations) Read(teamInstance domainname.InstanceName) (Reading, bool, error) {
	state, found, err := r.store.read(teamInstance, r.runs[teamInstance])
	if err != nil || !found {
		delete(r.runs, teamInstance)
	} else {
		r.runs[teamInstance] = state
	}
	return state, found, err
}

// List reads live registrations and releases observations of removed runs.
func (r *Registrations) List() ([]Reading, error) {
	runs, err := r.store.list(r.Read)
	if err == nil && len(runs) != len(r.runs) {
		live := make(map[domainname.InstanceName]Reading, len(runs))
		for _, run := range runs {
			live[run.Name()] = run
		}
		r.runs = live
	}
	return runs, err
}
