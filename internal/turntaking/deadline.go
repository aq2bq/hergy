package turntaking

import "time"

// NextDeadline is the earliest time an unchanged reading can settle a turn
// or a handoff. The caller schedules it alongside the observation feeds.
func (t *Instance) NextDeadline() time.Time {
	var first time.Time
	consider := func(at time.Time) {
		if first.IsZero() || at.Before(first) {
			first = at
		}
	}
	for _, member := range t.members {
		a := member.agent
		if a == nil || a.exited || !a.readiness.acceptsBox() {
			continue
		}
		if stop := a.stop; stop != nil {
			consider(stop.SeenAt.Add(SignalGrace))
		}
		if a.stoppedAt.IsZero() || member.question != nil || len(member.box) != 0 {
			continue
		}
		end := a.stoppedAt.Add(OpenGrace)
		if a.current != nil {
			consider(end)
		}
		for _, h := range t.handoffs {
			if h.to.member != member || h.state != Awaiting {
				continue
			}
			if opened, ok := h.legacyMessageTime(); ok {
				if h.message != nil && h.message.lastAttempt.After(opened) {
					opened = h.message.lastAttempt
				}
				deadline := opened.Add(OpenGrace)
				if deadline.Before(end) {
					deadline = end
				}
				consider(deadline)
			}
		}
	}
	return first
}
