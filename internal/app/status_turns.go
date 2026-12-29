package app

import (
	"strings"
	"time"

	"github.com/aq2bq/hergy/internal/display/status"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/statefile"
	"github.com/aq2bq/hergy/internal/turntaking"
	turnfile "github.com/aq2bq/hergy/internal/turntaking/statefile"
)

func readStatusTurns(launch *staffing.Launch, watching bool, now time.Time, observe func(Event)) (*turntaking.DisplayReading, []status.Undelivered) {
	dir, err := statefile.DefaultDir()
	if err != nil {
		return nil, nil
	}
	instance := launch.Name().String()
	// The inbox may still contain a file for a receipt the watcher just saved.
	// Read the checkpoint after the inbox so such files can be excluded.
	items, err := turnfile.ReadInbox(turnfile.InboxDir(dir, instance))
	if err != nil {
		warning(observe, strings.TrimSpace(i18n.Tf("turns.read_error", "inbox", err)))
	}
	model, legacy, err := turnfile.ReadInstance(turnfile.Path(dir, instance))
	if err != nil {
		warning(observe, strings.TrimSpace(i18n.Tf("turns.read_error", "checkpoint", err)))
	}
	roster := launch.Participations()
	var turn *turntaking.DisplayReading
	switch {
	case model != nil && model.Launch() != launch.Ref():
		model = nil
	case model != nil && watching:
		display := model.DisplayReading()
		turn = &display
	case legacy != nil:
		if watching {
			display := legacy.DisplayReading()
			turn = &display
		}
		legacy.Roster = turnfile.LegacyRoster{Launch: launch.Ref(), Name: instance, Members: roster, ReadAt: now}
		model, err = turnfile.ImportLegacy(*legacy)
		if err != nil {
			warning(observe, strings.TrimSpace(i18n.Tf("turns.read_error", "checkpoint", err)))
		}
	}
	var rows []status.Undelivered
	for _, row := range model.Undelivered(inboxMessages(items), roster, watching) {
		rows = append(rows, status.Undelivered{
			Member: row.Member, Count: row.Count, OldestAt: row.OldestAt, Reason: string(row.Reason),
		})
	}
	return turn, rows
}
