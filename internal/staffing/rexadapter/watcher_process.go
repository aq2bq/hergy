package rexadapter

import (
	"path"

	"github.com/aq2bq/hergy/internal/rexclient"
)

// WatcherProcess matches the foreground executable of a registered watcher.
func WatcherProcess(p rexclient.Process, bin string) bool {
	fg := p.Foreground
	if p.LastExit != nil || fg.PID <= 0 {
		return false
	}
	if bin == "" || bin == "hergy" {
		return fg.Name == "hergy" && path.Base(fg.Path) == "hergy"
	}
	return fg.Path == bin || fg.Argv0 == bin
}
