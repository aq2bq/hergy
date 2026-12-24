package sessionlog

import (
	"time"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
)

// Attempt is one start and the later observations of the same agent.
type Attempt struct {
	Start        Record
	Observations []Record
	closed       *Record
	gone         *Record
	replacement  *Record
	pending      bool
}

// canObserveLive reports whether the attempt could still own its live pane.
// A replacement ends live ownership even if its request time is missing.
func (a Attempt) canObserveLive() bool {
	return a.closed == nil && a.gone == nil && a.replacement == nil && !a.pending && a.Start.Reason != StartFailed
}

// End returns the earliest recorded end of the attempt. liveAt is the time
// the caller confirmed the same agent was still running, or zero.
func (a Attempt) End(liveAt time.Time) time.Time {
	var end time.Time
	if a.replacement != nil && a.replacement.RequestedAt != nil {
		end = *a.replacement.RequestedAt
	}
	for _, observation := range []*Record{a.closed, a.gone} {
		if observation != nil && !observation.At.IsZero() && (end.IsZero() || observation.At.Before(end)) {
			end = observation.At
		}
	}
	if !end.IsZero() {
		return end
	}
	if a.replacement != nil || a.pending {
		return time.Time{}
	}
	return liveAt
}

type agentSlot struct {
	name   string
	worker bool
}

type startKey struct {
	slot agentSlot
	pane domainname.PaneID
	kind string
	at   time.Time
}

func requestKey(record Record, slot agentSlot) startKey {
	key := startKey{slot: slot, pane: record.Pane, kind: record.Kind}
	if record.RequestedAt != nil {
		key.at = record.RequestedAt.UTC()
	}
	return key
}

// Attempts groups the observations in one generation in append order. A
// failed close cancels the immediately preceding close for that attempt.
func Attempts(records []Record, generation string) []Attempt {
	var out []Attempt
	index := make(map[agentSlot]int)
	pending := make(map[startKey]struct{})
	for _, record := range records {
		if record.Generation != generation || record.Agent == "" {
			continue
		}
		slot := agentSlot{name: record.Agent, worker: record.Worker}
		i, exists := index[slot]
		switch record.Phase {
		case Began, Booted:
			continue
		case Starting:
			pending[requestKey(record, slot)] = struct{}{}
			if exists && out[i].replacement == nil {
				out[i].replacement = &record
			}
		case Started:
			delete(pending, requestKey(record, slot))
			if exists && out[i].replacement == nil {
				out[i].replacement = &record
			}
			index[slot] = len(out)
			out = append(out, Attempt{Start: record, Observations: []Record{record}})
		case Closing, CloseFailed, Observed, Gone:
			if !exists || !sameAttempt(out[i].Start, record) {
				continue
			}
			out[i].addObservation(record)
		}
	}
	panes := make(map[domainname.PaneID]bool, len(pending))
	for key := range pending {
		panes[key.pane] = true
	}
	for i := range out {
		out[i].pending = panes[out[i].Start.Pane]
	}
	return out
}

func (a *Attempt) addObservation(record Record) {
	switch record.Phase {
	case Gone:
		a.gone = &record
	case CloseFailed:
		a.closed = nil
	case Closing:
		a.closed = &record
		a.Observations = append(a.Observations, record)
	case Observed:
		a.Observations = append(a.Observations, record)
	case Began, Booted, Starting, Started:
		// A start is handled by Attempts before attaching observations.
	}
}

func sameAttempt(start, observation Record) bool {
	if start.Pane != observation.Pane || start.Kind != observation.Kind {
		return false
	}
	if start.RequestedAt == nil || observation.RequestedAt == nil {
		return start.RequestedAt == observation.RequestedAt
	}
	return start.RequestedAt.Equal(*observation.RequestedAt)
}
