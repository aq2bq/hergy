package recovery

import (
	"iter"
	"slices"
	"time"
)

// NextReview is the next time a watcher can advance any observed phase.
func (record Record) NextReview(observed []Observation, now time.Time) time.Time {
	var next time.Time
	for _, o := range observed {
		p := record.Members[o.Member()]
		var deadline time.Time
		switch p.Kind {
		case Ended:
		case Settled:
			if !p.Since.IsZero() {
				deadline = p.Since.Add(EndGrace)
			}
		case Checking:
			grace := ReportGrace
			if o.Presence == Shell || o.Presence == Exited {
				grace = ShellGrace
			}
			deadline = p.Since.Add(grace)
			if o.Presence == Live && o.Report == NoReport {
				deadline = earlierDeadline(deadline, now.Add(time.Second))
			}
		case Waiting, NeedsPerson:
			if o.Presence == Live && o.Report == NoReport && o.On != NoClassifier && p.ObservesLive() {
				deadline = now.Add(time.Second)
			}
		case Restarting:
			deadline = p.Since.Add(ReportGrace)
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

// ReviewRequests offers the initial request and the next candidate whenever
// the caller continues after a fresh pane read rules out the current request.
func (record *Record) ReviewRequests(initial *Request, observed []Observation, now time.Time) iter.Seq[*Request] {
	return func(yield func(*Request) bool) {
		remaining := slices.Clone(observed)
		for req := initial; req != nil && yield(req); {
			for i := range remaining {
				if remaining[i].Member() == req.Member() {
					remaining[i].Busy = true
					break
				}
			}
			req = record.Step(record.Generation, record.Instance, now, remaining)
		}
	}
}
