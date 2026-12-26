//go:build darwin || linux

package statefile

import (
	"os"
	"path/filepath"

	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/statefile"
)

// HoldWatcher marks the team's watcher as running until the returned file closes.
func HoldWatcher(stateDir string, team name.InstanceName) (*os.File, error) {
	return statefile.SharedLock(watcherLockPath(stateDir, team))
}

// Watching reports whether a watcher holds the team's lock.
func Watching(stateDir string, team name.InstanceName) bool {
	f, err := os.OpenFile(watcherLockPath(stateDir, team), os.O_RDWR, 0)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	return statefile.Locked(f)
}

// Keep the inode in place after a watcher exits so all watchers lock the same file.
func watcherLockPath(stateDir string, team name.InstanceName) string {
	return filepath.Join(stateDir, "turns", team.String()+".watcher.lock")
}
