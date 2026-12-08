package transcript

import (
	"errors"
	"time"
)

// Window is the inclusive period a native session belonged to a team member
// or worker. A missing or reversed boundary leaves the session unreadable.
type Window struct {
	start time.Time
	end   time.Time
}

// Boundary errors distinguish why a session cannot be read.
var (
	ErrMissingStart = errors.New("missing session start time")
	ErrUnknownEnd   = errors.New("unknown session end time")
)

// NewWindow validates both bounds before events can be selected.
func NewWindow(start, end time.Time) (Window, error) {
	if start.IsZero() {
		return Window{}, ErrMissingStart
	}
	if end.IsZero() || end.Before(start) {
		return Window{}, ErrUnknownEnd
	}
	return Window{start: start, end: end}, nil
}

// Overlaps reports whether an event could belong to both windows.
func (w Window) Overlaps(other Window) bool {
	return !w.end.Before(other.start) && !other.end.Before(w.start)
}

// Contains reports whether a timestamp belongs to this inclusive window.
func (w Window) Contains(at time.Time) bool {
	return !at.IsZero() && !at.Before(w.start) && !at.After(w.end)
}

// Excluded counts readable events outside a session's window.
type Excluded struct {
	Before int
	After  int
}

// Limit retains the events with a timestamp inside the window, together with
// the reader's counts of records that could not be interpreted.
func (w Window) Limit(records Records) (Records, Excluded) {
	limited := Records{Malformed: records.Malformed, NoTimestamp: records.NoTimestamp}
	var excluded Excluded
	for _, event := range records.Events {
		switch {
		case event.At.IsZero():
			limited.NoTimestamp++
		case event.At.Before(w.start):
			excluded.Before++
		case event.At.After(w.end):
			excluded.After++
		default:
			limited.Events = append(limited.Events, event)
		}
	}
	return limited, excluded
}
