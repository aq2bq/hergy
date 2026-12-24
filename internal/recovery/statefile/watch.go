package statefile

import (
	"os"
	"path/filepath"
	"reflect"

	"github.com/aq2bq/hergy/internal/staffing"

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

// ChangedSince reports whether the persisted record needs to be rewritten.
func (w *Watch) ChangedSince(before recovery.Record) bool {
	return !reflect.DeepEqual(before, w.Record.Snapshot())
}

// LoadForLaunch reads the record belonging to the current launch, if any.
func LoadForLaunch(path string, launch staffing.LaunchRef) recovery.Record {
	var record recovery.Record
	if err := Load(path, &record); err != nil || !record.BelongsTo(launch) {
		return recovery.Record{}
	}
	return record
}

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

// ReleaseWhenIdle releases the lock once Recovery has stopped awaiting a report.
func (w *Watch) ReleaseWhenIdle() {
	if !w.Record.RestartInProgress() {
		w.ReleaseRestart()
	}
}
