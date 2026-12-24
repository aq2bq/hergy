package turns

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
)

// Load reads one team's turn. A file that is not there is a team whose turn
// hergy has not seen yet: the human holds it, and nothing waits.
func Load(path string, team domainname.Seen) (*State, error) {
	st, err := Lookup(path)
	if err == nil && st == nil {
		st = &State{Team: team, Holder: Human}
	}
	return st, err
}

// Lookup reads a recorded turn and returns nil when no state file exists.
func Lookup(path string) (*State, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	st := &State{}
	if err := json.Unmarshal(raw, st); err != nil {
		return nil, err
	}
	return st, nil
}

// Save writes the turn, whole, through a temporary file and a rename, so a
// reader never sees half of it.
func Save(path string, st *State) error {
	raw, err := json.MarshalIndent(st, "", " ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".turns-*")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(append(raw, '\n')); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), path)
}
