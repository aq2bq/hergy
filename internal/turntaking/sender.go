package turntaking

import (
	"time"

	"github.com/aq2bq/hergy/internal/recovery"
	"github.com/aq2bq/hergy/internal/staffing"
)

// tellParty imports Staffing's attribution. A sender in a different launch
// stays outside and keeps that launch and member identity.
func (t *Instance) tellParty(origin staffing.AcceptedTellOrigin) (Party, bool) {
	if !origin.Valid() {
		return Party{}, false
	}
	ref := origin.Member()
	if ref == (staffing.MemberRef{}) {
		return FromOutside(OutsideUnidentified), true
	}
	if ref.Launch != t.launch {
		return Party{outside: OutsideAgent, outsideMember: ref}, true
	}
	member := t.Member(ref)
	if member == nil {
		return Party{}, false
	}
	return member.Party(), true
}

// RecordLegacyTell consumes a v0.17 note or the explicit --from spelling.
// The older wire format has no sender verification evidence.
func (t *Instance) RecordLegacyTell(from, to, body string, at time.Time, disposition recovery.RecipientDisposition) *Tell {
	target := FromOutside(Human)
	if to != "human" {
		member := t.NamedMember(to)
		if member == nil {
			return nil
		}
		target = member.Party()
	}
	sender := FromOutside(OutsideUnidentified)
	if m := t.NamedMember(from); m != nil {
		sender = m.Party()
	}
	tell := t.recordTell(sender, target, body, at, disposition)
	if tell != nil {
		tell.handoff.inference = LegacyHandoffInference
	}
	return tell.view()
}
