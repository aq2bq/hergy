package statefile

import (
	"os"
	"path/filepath"

	"github.com/aq2bq/hergy/internal/recovery"
)

// Watch keeps a recovery record and its open restart lock for one watcher.
type Watch struct {
	Path   string
	Record recovery.Record
	lock   *os.File
}

// Load reads this watcher's recovery record.
func (w *Watch) Load() error { return Load(w.Path, &w.Record) }

// Save publishes this watcher's recovery record.
func (w *Watch) Save() error { return Save(w.Path, w.Record) }

// TryRestart acquires the machine's restart lock without waiting.
func (w *Watch) TryRestart() (bool, error) {
	lock, err := TryLock(filepath.Dir(w.Path))
	if err != nil || lock == nil {
		return false, err
	}
	w.lock = lock
	return true, nil
}

// ReleaseRestart releases the restart lock if the watcher holds it.
func (w *Watch) ReleaseRestart() {
	if w.lock != nil {
		_ = w.lock.Close()
		w.lock = nil
	}
}
