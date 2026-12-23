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
	return w.OverlapsAtPrecision(other, 0)
}

// OverlapsAtPrecision reports whether a truncated timestamp could belong to
// both windows, even if the windows themselves are disjoint.
func (w Window) OverlapsAtPrecision(other Window, precision time.Duration) bool {
	return !w.end.Truncate(precision).Before(other.start.Truncate(precision)) &&
		!other.end.Truncate(precision).Before(w.start.Truncate(precision))
}

// Contains reports whether the timestamp's possible interval intersects this
// inclusive window.
func (w Window) Contains(at time.Time, precision time.Duration) bool {
	return !at.IsZero() && !w.before(at, precision) && !at.After(w.end)
}

func (w Window) before(at time.Time, precision time.Duration) bool {
	if precision > 0 {
		// The next tick is outside the interval represented by at.
		return !at.Add(precision).After(w.start)
	}
	return at.Before(w.start)
}

// Excluded counts readable events outside a session's window.
type Excluded struct {
	Before int
	After  int
}

// Limit retains events that could have occurred within the window, together
// with the reader's counts of records that could not be interpreted.
func (w Window) Limit(records Records) (Records, Excluded) {
	limited := Records{Malformed: records.Malformed, NoTimestamp: records.NoTimestamp, Precision: records.Precision}
	var excluded Excluded
	for _, event := range records.Events {
		switch {
		case event.At.IsZero():
			limited.NoTimestamp++
		case w.before(event.At, records.Precision):
			excluded.Before++
		case event.At.After(w.end):
			excluded.After++
		default:
			limited.Events = append(limited.Events, event)
		}
	}
	return limited, excluded
}
