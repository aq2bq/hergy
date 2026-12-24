//go:build darwin || linux

package turns

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/ops/internal/terminal/rexid"
	"golang.org/x/sys/unix"
)

// WatcherPane identifies an independently started watcher by its process and
// its Rex block. It is observational and does not register a block to the team.
type WatcherPane struct {
	PID   int
	Block rexid.Block
}

func watcherPaneDir(stateDir string, team name.TeamName) string {
	return filepath.Join(stateDir, "turns", team.String()+".watcher-panes")
}

// HoldWatcherPane makes this watcher observable for as long as it holds its
// marker. A failure only affects resume reporting for this watcher.
func HoldWatcherPane(stateDir string, team name.TeamName, block rexid.Block) func() {
	dir := watcherPaneDir(stateDir, team)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return func() {}
	}
	path := filepath.Join(dir, strconv.Itoa(os.Getpid())+"."+block.String())
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return func() {}
	}
	if err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		_ = f.Close()
		return func() {}
	}
	return func() {
		_ = os.Remove(path)
		_ = f.Close()
	}
}

// WatcherPanes returns only markers held by live watchers. Abrupt exits leave
// unlocked files, so a reused PID does not make a stale marker live.
func WatcherPanes(stateDir string, team name.TeamName) []WatcherPane {
	dir := watcherPaneDir(stateDir, team)
	entries, err := os.ReadDir(dir)
	if err != nil || !Watching(stateDir, team) {
		return nil
	}
	var panes []WatcherPane
	for _, entry := range entries {
		if !entry.Type().IsRegular() {
			continue
		}
		rawPID, rawBlock, _ := strings.Cut(entry.Name(), ".")
		pid, pidErr := strconv.Atoi(rawPID)
		block, blockErr := rexid.ParseBlock(rawBlock)
		if pidErr == nil && pid > 0 && blockErr == nil && paneMarkerHeld(filepath.Join(dir, entry.Name())) {
			panes = append(panes, WatcherPane{PID: pid, Block: block})
		}
	}
	return panes
}

func paneMarkerHeld(path string) bool {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	return errors.Is(unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB), unix.EWOULDBLOCK)
}
