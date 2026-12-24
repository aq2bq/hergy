package turns

import (
	"os"

	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/turntaking"
	turnfile "github.com/aq2bq/hergy/internal/turntaking/statefile"
)

// Tell is the wire note from hergy tell.
type Tell = turnfile.Tell

// Signal is the wire note from a completion hook.
type Signal = turnfile.Signal

// WatcherPane describes a held marker for an independent watcher.
type WatcherPane = turnfile.WatcherPane

// SignalGrace is the grace used after an agy done report.
const SignalGrace = turntaking.SignalGrace

// Path locates the turn state file.
func Path(stateDir, team string) string { return turnfile.Path(stateDir, team) }

// LogPath locates the watcher log.
func LogPath(stateDir, team string) string { return turnfile.LogPath(stateDir, team) }

// Clear removes the state and pending note files.
func Clear(stateDir, team string) error { return turnfile.Clear(stateDir, team) }

// TellDir locates the directory of pending tells.
func TellDir(stateDir, team string) string { return turnfile.TellDir(stateDir, team) }

// SignalDir locates the directory of pending hooks.
func SignalDir(stateDir, team string) string { return turnfile.SignalDir(stateDir, team) }

// WriteTell queues the tell for the watcher.
func WriteTell(dir string, tell Tell) error { return turnfile.WriteTell(dir, tell) }

// WriteSignal queues the hook for the watcher.
func WriteSignal(dir string, sig Signal) error { return turnfile.WriteSignal(dir, sig) }

// TakeTells consumes queued tells in order.
func TakeTells(dir string) ([]Tell, error) { return turnfile.TakeTells(dir) }

// TakeSignals consumes queued hooks in order.
func TakeSignals(dir string) ([]Signal, error) { return turnfile.TakeSignals(dir) }

// HoldWatcher registers a live watcher until the file closes.
func HoldWatcher(stateDir string, team name.TeamName) (*os.File, error) {
	return turnfile.HoldWatcher(stateDir, team)
}

// Watching reports whether a watcher holds the marker.
func Watching(stateDir string, team name.TeamName) bool {
	return turnfile.Watching(stateDir, team)
}

// WatcherPanes reads the live markers for independently started watchers.
func WatcherPanes(stateDir string, team name.TeamName) []WatcherPane {
	return turnfile.WatcherPanes(stateDir, team)
}
