package app

import (
	domainname "github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/staffing"
	turnrex "github.com/aq2bq/hergy/internal/turntaking/rexadapter"
)

const outsideTurnLabel = "human"

func turnMemberLabel(ref staffing.AgentRef, teamInstance domainname.Seen) string {
	return domainname.ShortIn(domainname.Observe(ref.Member.Name), teamInstance).String()
}

func (w *turnWatcher) effects(names map[string]domainname.Seen) turnrex.Effects {
	return turnrex.Effects{
		Instance: w.watch.Instance(), Band: w.band, Log: w.out, Prompt: w.terminal, Clock: w.clock,
		Target:   func(short string) (domainname.Target, error) { return w.target(names, short) },
		Recovery: w.recipientDisposition,
		SendTeam: w.sendTeamAnswer,
	}
}
