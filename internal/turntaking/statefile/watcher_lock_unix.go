//go:build darwin || linux

package statefile

import (
	"os"
	"path/filepath"

	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/statefile"
)

// HoldWatcher marks the team instance's watcher as running until the returned file closes.
func HoldWatcher(stateDir string, teamInstance name.InstanceName) (*os.File, error) {
	return statefile.SharedLock(watcherLockPath(stateDir, teamInstance))
}

// Watching reports whether a watcher holds the team instance's lock.
func Watching(stateDir string, teamInstance name.InstanceName) bool {
	f, err := os.OpenFile(watcherLockPath(stateDir, teamInstance), os.O_RDWR, 0)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	return statefile.Locked(f)
}

// Keep the inode in place after a watcher exits so all watchers lock the same file.
func watcherLockPath(stateDir string, teamInstance name.InstanceName) string {
	return filepath.Join(stateDir, "turns", teamInstance.String()+".watcher.lock")
}
