package statefile

import (
	"maps"
	"slices"
	"time"

	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/turntaking"
)

// Watch holds the turn record loaded by one watcher.
type Watch struct {
	Path     string
	team     *turntaking.Instance
	legacy   *LegacyState
	previous []turntaking.PaneReading
}

// Load reads the team instance record before the watcher takes any notes.
func (w *Watch) Load() error {
	model, legacy, err := ReadInstance(w.Path)
	if err != nil {
		return err
	}
	w.team, w.legacy = model, legacy
	return nil
}

// Prepare binds the launch and its participations to the watched Team instance. The old
// record is retained until its parties can be matched to these participations.
func (w *Watch) Prepare(launch staffing.LaunchRef, name string, participations []staffing.Participation, at time.Time) (bool, error) {
	if w.team != nil && w.team.Launch() == launch {
		return w.team.SetParticipations(participations, at), nil
	}
	if w.legacy == nil {
		w.team = turntaking.NewInstance(launch)
		w.team.SetParticipations(participations, at)
		return true, nil
	}
	legacy := *w.legacy
	legacy.Roster = LegacyRoster{Launch: launch, Name: name, Members: participations, ReadAt: at}
	teamInstance, err := ImportLegacy(legacy)
	if err != nil {
		return false, err
	}
	w.legacy, w.team = nil, teamInstance
	return true, nil
}

// Instance returns the team instance once a model has been loaded or prepared.
func (w *Watch) Instance() *turntaking.Instance { return w.team }

// Display supplies the watcher with the currently available display.
func (w *Watch) Display() turntaking.DisplayReading {
	if w.team != nil {
		return w.team.DisplayReading()
	}
	if w.legacy != nil {
		return w.legacy.DisplayReading()
	}
	return turntaking.DisplayReading{Holder: turntaking.FromOutside(turntaking.Human).Label()}
}

// ReadPanes advances the team instance and remembers the current pane observations.
func (w *Watch) ReadPanes(reading turntaking.PaneReadings) ([]turntaking.PaneEffect, bool) {
	reading.Before = w.previous
	changed := !slices.Equal(w.previous, reading.Now)
	effects := w.team.ReadPanes(reading)
	w.previous = reading.Now
	return effects, changed
}

// Save publishes the updated checkpoint and its compatibility projection.
func (w *Watch) Save(name string) error { return Write(w.Path, name, w.team) }

// Pending supplies the question and box display, including on the first draw
// before an old record can be imported.
func (w *Watch) Pending() turntaking.PendingReading {
	if w.team != nil {
		return w.team.Pending()
	}
	if w.legacy == nil {
		return turntaking.PendingReading{}
	}
	if names := slices.Sorted(maps.Keys(w.legacy.Asked)); len(names) > 0 {
		return turntaking.PendingReading{QuestionMember: names[0], Waiting: w.legacy.Asked[names[0]].Waiting}
	}
	return turntaking.PendingReading{Boxed: slices.Sorted(maps.Keys(w.legacy.Pending))}
}

// NextDeadline returns the next turn grace deadline for the watcher.
func (w *Watch) NextDeadline() time.Time {
	if w.team == nil {
		return time.Time{}
	}
	return w.team.NextDeadline()
}
