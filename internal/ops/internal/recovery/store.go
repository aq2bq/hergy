package recovery

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

// Path is the per-team recovery record in hergy's state directory.
func Path(dir, team string) string {
	return filepath.Join(dir, "recovery", team+".json")
}

// Load reads a whole recovery record or initializes an empty one.
func Load(path string, record *Record) error {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		*record = Record{}
		return nil
	}
	if err != nil {
		return err
	}
	*record = Record{}
	return json.Unmarshal(raw, record)
}

// Save publishes a complete recovery record through an atomic rename.
func Save(path string, record Record) error {
	raw, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, ".recovery-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(file.Name()) }()
	_, err = file.Write(append(raw, '\n'))
	if err := errors.Join(err, file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}

// Clear removes the record when the team stops.
func Clear(dir, team string) error {
	err := os.Remove(Path(dir, team))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// Pending reports whether a recipient from this generation is still recovering.
func (r Record) Pending(generation, instance, member string) bool {
	if generation != r.Generation || r.Instance == "" || instance == "" {
		return false
	}
	phase := r.Members[member]
	return phase.Kind != Ended && (r.Instance != instance || (phase.Kind != "" && phase.Kind != Settled))
}
