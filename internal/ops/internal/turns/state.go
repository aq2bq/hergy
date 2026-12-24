package turns

import (
	domainname "github.com/aq2bq/hergy/internal/domain/name"
	turnfile "github.com/aq2bq/hergy/internal/turntaking/statefile"
)

// Load reads one team's turn. A file that is not there is a team whose turn
// hergy has not seen yet: the human holds it, and nothing waits.
func Load(path string, team domainname.Seen) (*State, error) {
	st, err := Lookup(path)
	if err == nil && st == nil {
		st = &State{Team: team.String(), Holder: Human}
	}
	return st, err
}

// Lookup reads a recorded turn and returns nil when no state file exists.
func Lookup(path string) (*State, error) {
	_, state, err := turnfile.Read(path)
	if err != nil || state.Team == "" {
		return nil, err
	}
	return &state, nil
}

// Save writes the v0.17 view.
func Save(path string, st *State) error {
	return turnfile.WriteLegacy(path, st)
}
