package staffing

import (
	"cmp"
	"slices"

	"github.com/aq2bq/hergy/internal/domain/name"
)

// Participation couples a registered member identity with its displayed label.
// Agent is empty until the member has a placed invocation.
type Participation struct {
	Label  string
	Member MemberRef
	Agent  AgentRef
	Hirer  MemberRef
}

// Participations lists the launch's registered starts in label order. A hire
// gives the worker its member identity and connects it to a registered hirer.
func (l *Launch) Participations() []Participation {
	teamInstance := l.Name()
	naming := name.RunningNames(teamInstance.Ref())
	participations := make([]Participation, 0, len(l.registration.Invocations))
	for label, invocation := range l.registration.Invocations {
		ref := l.Member(label)
		row := Participation{Label: naming.Short(label), Member: ref}
		if invocation.Pane != "" {
			row.Agent = AgentRef{Member: ref, ID: invocation.ID, Pane: invocation.Pane}
		}
		if worker, hired := l.HiredWorker(label); hired {
			hirer, err := name.ParseMemberName(worker.From)
			if err == nil {
				full := naming.Member(hirer)
				if _, started := l.registration.Invocations[full]; started {
					row.Hirer = l.Member(full)
				}
			}
		}
		participations = append(participations, row)
	}
	slices.SortFunc(participations, func(a, b Participation) int { return cmp.Compare(a.Label, b.Label) })
	return participations
}
