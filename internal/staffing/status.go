package staffing

import (
	"slices"
	"strings"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
)

// StatusAgent identifies one observed invocation in a status inventory.
type StatusAgent struct {
	Label string
	Pane  PaneRef
	Kind  agentkind.Kind
}

// StatusMember pairs one roster entry with the index of its live observation.
type StatusMember struct {
	Name         string
	Role         string
	Kind         agentkind.Kind
	Observation  int
	Live, Worker bool
}

// StatusRoster answers in definition order, followed by other registered
// members by name and then by workers in hire order.
func (l *Launch) StatusRoster(configured []MemberStart, observed []StatusAgent) []StatusMember {
	live := make(map[string]int, len(observed))
	for i, observation := range observed {
		if _, exists := live[observation.Label]; exists {
			continue
		}
		if current, ok := l.Agent(observation.Label); ok && current.Ref.Pane == observation.Pane {
			live[observation.Label] = i
		}
	}

	roster := make([]StatusMember, 0, len(configured))
	seen := make(map[string]bool, len(configured))
	add := func(label, role string, kind agentkind.Kind, worker bool) {
		if seen[label] {
			return
		}
		seen[label] = true
		index, running := live[label]
		if running && !observed[index].Kind.IsZero() {
			kind = observed[index].Kind
		}
		roster = append(roster, StatusMember{Name: label, Role: role, Kind: kind, Observation: index, Live: running, Worker: worker})
	}
	for _, member := range configured {
		add(member.Name.String(), member.Role, member.Kind, false)
	}
	invocations := l.Invocations()
	slices.SortFunc(invocations, func(a, b Invocation) int { return strings.Compare(a.Label, b.Label) })
	for _, invocation := range invocations {
		if _, hired := l.HiredWorker(invocation.Label); !hired {
			add(invocation.Label, "", invocation.Kind, false)
		}
	}
	for _, hire := range l.Hires() {
		invocation, _ := l.Invocation(hire.Name)
		add(hire.Name, "", invocation.Kind, true)
	}
	return roster
}
