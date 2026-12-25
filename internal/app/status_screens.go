package app

import (
	"maps"
	"time"

	"github.com/aq2bq/hergy/internal/display/status/screenlog"
	"github.com/aq2bq/hergy/internal/turntaking"
)

// observeStatusScreens reads the panes selected by Staffing and persists their baselines.
func observeStatusScreens(roster turntaking.StatusRoster, read func(string) (string, error), now func() time.Time) {
	hashes := make([]string, len(roster.Members))
	for _, target := range roster.Screens() {
		if screen, err := read(target.Name); err == nil {
			hashes[target.Index] = screenlog.Hash(screen)
		}
	}

	log, err := screenlog.Open()
	if err != nil {
		return
	}
	previous, err := log.Read()
	if err != nil {
		return
	}
	at := operationTime(now)
	next := make(map[string]screenlog.Entry, len(previous))
	maps.Copy(next, previous)
	for i := range roster.Members {
		row := &roster.Members[i]
		prior := previous[row.Member.Name]
		baseline := turntaking.ScreenReading{Hash: prior.Hash, At: prior.At}
		reading, unchanged := baseline.ObserveScreen(hashes[i], row.Member.Live, row.Readiness, at)
		row.UnchangedMinutes = unchanged
		if reading.Hash != prior.Hash {
			next[row.Member.Name] = screenlog.Entry{Hash: reading.Hash, At: reading.At}
		}
	}
	_ = log.Write(next)
}
