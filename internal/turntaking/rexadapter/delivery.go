package rexadapter

import (
	domainname "github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"
	"github.com/aq2bq/hergy/internal/turntaking"
)

// DeliveryObservation classifies the terminal receipt for Turn-taking.
func DeliveryObservation(err error) turntaking.DeliveryObservation {
	switch {
	case err == nil:
		return turntaking.InputConfirmed
	case staffingrex.Is(err, staffingrex.NoStatus):
		return turntaking.InputWithoutStatus
	case staffingrex.Is(err, staffingrex.NotReady):
		return turntaking.InputNotReady
	case staffingrex.Is(err, staffingrex.Gone):
		return turntaking.InputRecipientGone
	case staffingrex.Is(err, staffingrex.Unconfirmed):
		return turntaking.InputUnconfirmed
	default:
		return turntaking.InputFailed
	}
}

// FindTellParty matches the user's spelling against the observed recipients.
func FindTellParty(team domainname.Seen, parties []domainname.Seen, raw string) (domainname.Seen, error) {
	// The short spelling wins, as it does for definition members.
	for _, p := range parties {
		if domainname.ShortIn(p, team).String() == raw {
			return p, nil
		}
	}
	for _, p := range parties {
		if p.String() == raw {
			return p, nil
		}
	}
	return domainname.Seen{}, i18n.Errorf("error.tell_target_unknown", raw)
}
