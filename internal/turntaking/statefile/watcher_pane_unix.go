//go:build darwin || linux

package statefile

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/rexclient/rexid"
	"github.com/aq2bq/hergy/internal/statefile"
)

// WatcherPane identifies an independently started watcher by its process and
// its Rex block. It is observational and does not register a block to the team instance.
type WatcherPane struct {
	PID   int
	Block rexid.Block
}

func watcherPaneDir(stateDir string, teamInstance name.InstanceName) string {
	return filepath.Join(stateDir, "turns", teamInstance.String()+".watcher-panes")
}

// HoldWatcherPane makes this watcher observable for as long as it holds its
// marker. A failure only affects resume reporting for this watcher.
func HoldWatcherPane(stateDir string, teamInstance name.InstanceName, block rexid.Block) func() {
	dir := watcherPaneDir(stateDir, teamInstance)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return func() {}
	}
	path := filepath.Join(dir, strconv.Itoa(os.Getpid())+"."+block.String())
	f, err := statefile.TryLock(path)
	if err != nil || f == nil {
		return func() {}
	}
	return func() {
		_ = os.Remove(path)
		_ = f.Close()
	}
}

// WatcherPanes returns only markers held by live watchers. Abrupt exits leave
// unlocked files, so a reused PID does not make a stale marker live.
func WatcherPanes(stateDir string, teamInstance name.InstanceName) []WatcherPane {
	dir := watcherPaneDir(stateDir, teamInstance)
	entries, err := os.ReadDir(dir)
	if err != nil || !Watching(stateDir, teamInstance) {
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
	return statefile.Locked(f)
}
