package turns

import (
	"os"

	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/rexclient/rexid"
	"github.com/aq2bq/hergy/internal/turntaking"
	turnfile "github.com/aq2bq/hergy/internal/turntaking/statefile"
)

// These names keep existing readers compiling while they switch to turnfile.
type Tell = turnfile.Tell
type Signal = turnfile.Signal
type NoteAction = turnfile.NoteAction
type WatcherPane = turnfile.WatcherPane

const (
	SignalGrace = turntaking.SignalGrace
	TakeNote    = turnfile.TakeNote
	KeepNote    = turnfile.KeepNote
	DiscardNote = turnfile.DiscardNote
)

func Path(stateDir, team string) string    { return turnfile.Path(stateDir, team) }
func LogPath(stateDir, team string) string { return turnfile.LogPath(stateDir, team) }
func Clear(stateDir, team string) error    { return turnfile.Clear(stateDir, team) }

func TellDir(stateDir, team string) string     { return turnfile.TellDir(stateDir, team) }
func SignalDir(stateDir, team string) string   { return turnfile.SignalDir(stateDir, team) }
func WriteTell(dir string, tell Tell) error    { return turnfile.WriteTell(dir, tell) }
func WriteSignal(dir string, sig Signal) error { return turnfile.WriteSignal(dir, sig) }
func TakeTells(dir string) ([]Tell, error)     { return turnfile.TakeTells(dir) }
func TakeSignals(dir string) ([]Signal, error) { return turnfile.TakeSignals(dir) }

func TakeReadySignals(dir string, selectNote func(Signal) NoteAction) ([]Signal, error) {
	return turnfile.TakeReadySignals(dir, selectNote)
}

func HoldWatcher(stateDir string, team name.TeamName) (*os.File, error) {
	return turnfile.HoldWatcher(stateDir, team)
}

func Watching(stateDir string, team name.TeamName) bool {
	return turnfile.Watching(stateDir, team)
}

func HoldWatcherPane(stateDir string, team name.TeamName, block rexid.Block) func() {
	return turnfile.HoldWatcherPane(stateDir, team, block)
}

func WatcherPanes(stateDir string, team name.TeamName) []WatcherPane {
	return turnfile.WatcherPanes(stateDir, team)
}
