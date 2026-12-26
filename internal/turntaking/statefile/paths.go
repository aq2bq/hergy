package statefile

import (
	"os"
	"path/filepath"
)

// Path is where one team instance's turn stands: <stateDir>/turns/<team>.json, beside
// activity.json and the launch record. stateDir is hergy's state directory
// ($XDG_STATE_HOME/hergy or ~/.local/state/hergy), which the caller resolves.
func Path(stateDir, teamInstance string) string {
	return filepath.Join(stateDir, "turns", teamInstance+".json")
}

// LogPath is where the watcher's sentences go, stamped with the time:
// <stateDir>/turns/<team>.log. hergy down leaves it, so a day's relay can be
// read back after the team instance is gone (r-4e04).
func LogPath(stateDir, teamInstance string) string {
	return filepath.Join(stateDir, "turns", teamInstance+".log")
}

// Clear forgets one team instance's turn: the state file, the signals and the tells
// that waited. hergy down calls it once the team instance's panes are closed, so the
// next team instance of that name starts with the human holding the turn.
func Clear(stateDir, teamInstance string) error {
	var first error
	for _, path := range []string{Path(stateDir, teamInstance), SignalDir(stateDir, teamInstance), TellDir(stateDir, teamInstance), InboxDir(stateDir, teamInstance)} {
		if err := os.RemoveAll(path); err != nil && first == nil {
			first = err
		}
	}
	return first
}
