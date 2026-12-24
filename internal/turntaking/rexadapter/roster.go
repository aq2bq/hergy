package rexadapter

import (
	"cmp"
	"slices"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/staffing"
	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"
	"github.com/aq2bq/hergy/internal/turntaking"
)

// Participations combines Staffing's saved registrations and the watcher
// roster. Rex-only members are observable before their registration is saved.
func Participations(launch *staffing.Launch, configured []domainname.MemberName, live []staffingrex.Agent) []turntaking.Participation {
	names := map[string]string{}
	hirers := map[string]string{}
	for _, m := range configured {
		names[m.String()] = domainname.RunningNames(launch.Name().Ref()).Member(m)
	}
	for _, worker := range launch.Hires() {
		short := domainname.ShortIn(domainname.Observe(worker.Name), launch.Name().Observation()).String()
		names[short], hirers[short] = worker.Name, worker.From
	}
	panes := map[string]staffing.PaneRef{}
	for _, agent := range live {
		short := domainname.ShortIn(agent.Name, launch.Name().Observation()).String()
		names[short] = agent.Name.String()
		panes[short] = staffing.PaneRef(agent.PaneID.String())
	}
	var roster []turntaking.Participation
	for short, name := range names {
		member := launch.Member(name)
		ref := staffing.AgentRef{Member: member, Pane: panes[short]}
		if registered, ok := launch.Agent(name); ok && registered.Ref.Pane != "" {
			ref = registered.Ref
		}
		row := turntaking.Participation{Label: short, Member: member, Agent: ref}
		if full := names[hirers[short]]; full != "" {
			row.Hirer = launch.Member(full)
		}
		roster = append(roster, row)
	}
	slices.SortFunc(roster, func(a, b turntaking.Participation) int { return cmp.Compare(a.Label, b.Label) })
	return roster
}

// Target uses the witnessed name before building a target from the definition
// or worker spelling. An invalid orphan follows the absent-recipient path.
func Target(team domainname.TeamName, witnessed domainname.Seen, member domainname.MemberName, short string) (domainname.Target, error) {
	if witnessed.String() != "" {
		return witnessed, nil
	}
	if target, err := team.Member(member); err == nil {
		return target, nil
	}
	if worker, err := domainname.ParseWorkerName(short); err == nil {
		if target, err := team.Worker(worker); err == nil {
			return target, nil
		}
	}
	return nil, i18n.Errorf("error.no_member", short)
}
