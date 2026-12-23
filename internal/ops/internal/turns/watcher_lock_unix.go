//go:build darwin || linux

package turns

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/aq2bq/hergy/internal/domain/name"
	"golang.org/x/sys/unix"
)

// HoldWatcher marks the team's watcher as running until the returned file closes.
func HoldWatcher(stateDir string, team name.TeamName) (*os.File, error) {
	path := watcherLockPath(stateDir, team)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := unix.Flock(int(f.Fd()), unix.LOCK_SH); err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}

// Watching reports whether a watcher holds the team's lock.
func Watching(stateDir string, team name.TeamName) bool {
	f, err := os.OpenFile(watcherLockPath(stateDir, team), os.O_RDWR, 0)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	return errors.Is(unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB), unix.EWOULDBLOCK)
}

// Keep the inode in place after a watcher exits so all watchers lock the same file.
func watcherLockPath(stateDir string, team name.TeamName) string {
	return filepath.Join(stateDir, "turns", team.String()+".watcher.lock")
}
