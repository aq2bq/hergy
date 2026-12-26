package recovery

import (
	"iter"
	"slices"
	"time"

	"github.com/aq2bq/hergy/internal/staffing"
)

// NextReview is the next time a watcher can advance any observed phase.
func (record Record) NextReview(observed []Observation, now time.Time) time.Time {
	var next time.Time
	for _, o := range observed {
		p, found := record.Members[o.Member()]
		if !found {
			continue
		}
		var deadline time.Time
		switch state := p.State.(type) {
		case SettledPhase:
			if !state.ExitSeen.IsZero() {
				deadline = state.ExitSeen.Add(EndGrace)
			}
		case CheckingPhase:
			grace := ReportGrace
			if o.Presence == Shell || o.Presence == Exited {
				grace = ShellGrace
			}
			deadline = state.Since.Add(grace)
			if o.Presence == Live && o.Report == NoReport {
				deadline = earlierDeadline(deadline, now.Add(time.Second))
			}
		case WaitingPhase, NeedsPersonPhase:
			if o.Presence == Live && o.Report == NoReport && o.On != NoClassifier && p.ObservesLive() {
				deadline = now.Add(time.Second)
			}
		case RestartingPhase:
			deadline = state.Since.Add(ReportGrace)
		case EndedPhase, UnknownPhase:
		}
		if !deadline.IsZero() {
			if !now.Before(deadline) {
				deadline = now.Add(time.Second)
			}
			next = earlierDeadline(next, deadline)
		}
	}
	return next
}

func earlierDeadline(a, b time.Time) time.Time {
	if a.IsZero() || !b.IsZero() && b.Before(a) {
		return b
	}
	return a
}

// ReviewCandidates offers the next candidate whenever a fresh pane read
// rules out the current request. A stale registration ends the whole review.
func (record *Record) ReviewCandidates(launch *staffing.Launch, initial *Request, observed []Observation, now time.Time) iter.Seq2[*Request, staffing.Agent] {
	return func(yield func(*Request, staffing.Agent) bool) {
		remaining := slices.Clone(observed)
		for req := initial; req != nil; req = record.Step(record.Generation, record.Instance, now, remaining) {
			agent, ok := launch.CurrentAgent(req.Agent())
			if !ok || !yield(req, agent) {
				return
			}
			for i := range remaining {
				if remaining[i].Member() == req.Member() {
					remaining[i].Busy = true
					break
				}
			}
		}
	}
}
