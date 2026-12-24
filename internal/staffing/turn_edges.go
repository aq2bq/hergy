package staffing

import (
	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/settings"
)

// TurnEdge identifies two registered members connected by a definition edge.
type TurnEdge struct {
	From, To MemberRef
}

// TurnEdges resolves the registered endpoints of the last confirmed prompt's
// edges. An older receipt without destinations uses the loaded definition.
func (l *Launch) TurnEdges(fallback []settings.Edge) []TurnEdge {
	naming := name.RunningNames(l.Name().Ref())
	members := make(map[string]MemberRef)
	for label := range l.registration.Invocations {
		if _, hired := l.HiredWorker(label); !hired {
			members[naming.Short(label)] = l.Member(label)
		}
	}
	var out []TurnEdge
	add := func(from, to MemberRef) {
		if from.Name != "" && to.Name != "" {
			out = append(out, TurnEdge{From: from, To: to})
		}
	}
	known := make(map[MemberRef]bool)
	for _, receipt := range l.registration.Received {
		label := receipt.Input.Agent.Member.Name
		member := members[naming.Short(label)]
		if member.Name != label || label == "" || receipt.Input.TurnDestinations == nil {
			continue
		}
		known[member] = true
		for _, destination := range receipt.Input.TurnDestinations {
			add(member, members[destination])
		}
	}
	for _, edge := range fallback {
		from := members[edge.From.Name]
		if !known[from] {
			add(from, members[edge.To.Name])
		}
	}
	return out
}
