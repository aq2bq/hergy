package sessionlog

import "time"

// Attempt is one start and the later observations of the same agent.
type Attempt struct {
	Start        Record
	Observations []Record
	closed       *Record
	replacement  *Record
}

// End returns the known end of this attempt. liveAt is the time the caller
// confirmed the same agent was still running in this run, or zero.
func (a Attempt) End(liveAt time.Time) time.Time {
	if a.closed != nil {
		return a.closed.At
	}
	if a.replacement != nil {
		if a.replacement.RequestedAt == nil {
			return time.Time{}
		}
		return *a.replacement.RequestedAt
	}
	return liveAt
}

type agentSlot struct {
	name   string
	worker bool
}

// Attempts groups the observations in one generation in append order. A
// failed close cancels the immediately preceding close for that attempt.
func Attempts(records []Record, generation string) []Attempt {
	var out []Attempt
	index := make(map[agentSlot]int)
	for _, record := range records {
		if record.Generation != generation || record.Herdr == "" {
			continue
		}
		slot := agentSlot{name: record.Herdr, worker: record.Worker}
		i, exists := index[slot]
		switch record.Phase {
		case Began:
			continue
		case Started:
			if exists {
				out[i].replacement = &record
			}
			index[slot] = len(out)
			out = append(out, Attempt{Start: record, Observations: []Record{record}})
		case Closing, CloseFailed:
			if !exists || !sameAttempt(out[i].Start, record) {
				continue
			}
			if record.Phase == CloseFailed {
				out[i].closed = nil
				continue
			}
			out[i].closed = &record
			out[i].Observations = append(out[i].Observations, record)
		}
	}
	return out
}

func sameAttempt(start, observation Record) bool {
	if start.Pane != observation.Pane {
		return false
	}
	if start.RequestedAt == nil || observation.RequestedAt == nil {
		return start.RequestedAt == observation.RequestedAt
	}
	return start.RequestedAt.Equal(*observation.RequestedAt)
}
