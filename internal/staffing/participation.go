package staffing

import (
	"cmp"
	"slices"

	"github.com/aq2bq/hergy/internal/domain/name"
)

// Participation couples launch identities with the member's displayed label.
// An observation without a registered invocation carries no invocation ID.
type Participation struct {
	Label  string
	Member MemberRef
	Agent  AgentRef
	Hirer  MemberRef
}

// Participations combines the configured members, the launch's hires and
// observed panes. A member visible in Rex can precede its saved registration.
func (l *Launch) Participations(configured []name.MemberName, observed []PaneObservation) []Participation {
	team := l.Name()
	names := map[string]string{}
	hirers := map[string]string{}
	for _, member := range configured {
		names[member.String()] = name.RunningNames(team.Ref()).Member(member)
	}
	for _, worker := range l.registration.Hires {
		short := name.ShortIn(name.Observe(worker.Name), team.Observation()).String()
		names[short], hirers[short] = worker.Name, worker.From
	}
	panes := map[string]PaneRef{}
	for _, observation := range observed {
		short := name.ShortIn(name.Observe(observation.Label), team.Observation()).String()
		names[short] = observation.Label
		panes[short] = observation.Pane
	}
	var participations []Participation
	for short, label := range names {
		member := l.Member(label)
		ref := AgentRef{Member: member, Pane: panes[short]}
		if registered, ok := l.Agent(label); ok {
			ref = registered.Ref
		}
		row := Participation{Label: short, Member: member, Agent: ref}
		if full := names[hirers[short]]; full != "" {
			row.Hirer = l.Member(full)
		}
		participations = append(participations, row)
	}
	slices.SortFunc(participations, func(a, b Participation) int { return cmp.Compare(a.Label, b.Label) })
	return participations
}
