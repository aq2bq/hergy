package app

import (
	"time"

	"github.com/aq2bq/hergy/internal/agentcli"
	domainname "github.com/aq2bq/hergy/internal/domain/name"
	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"

	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/turntaking"
	"github.com/aq2bq/hergy/internal/turntaking/rexadapter"
	turnfile "github.com/aq2bq/hergy/internal/turntaking/statefile"
)

func (w *turnWatcher) prepareTurnModel(launch *staffing.Launch, at time.Time) (bool, error) {
	return w.watch.Prepare(launch.Ref(), w.team.String(), launch.Participations(), at)
}

func (w *turnWatcher) applyTurnEdges(launch *staffing.Launch) bool {
	team := w.watch.Team()
	definitionMembers := make(map[string]*turntaking.Member)
	for _, member := range team.Members() {
		member.SetAnswerName(member.Ref().Name)
		if _, hired := launch.HiredWorker(member.Ref().Name); !hired {
			definitionMembers[member.Name] = member
		}
	}

	var defined []turntaking.Edge
	add := func(from, to *turntaking.Member) {
		if from != nil && to != nil {
			defined = append(defined, turntaking.Edge{From: from.Party(), To: to.Party()})
		}
	}
	known := make(map[staffing.MemberRef]bool)
	for _, receipt := range launch.ReceivedPrompts() {
		member := team.Member(launch.Member(receipt.Name))
		if member == nil || definitionMembers[member.Name] != member || receipt.TurnDestinations == nil {
			continue
		}
		known[member.Ref()] = true
		for _, destination := range receipt.TurnDestinations {
			add(member, definitionMembers[destination])
		}
	}
	for _, edge := range w.graph.DefinedEdges {
		from := definitionMembers[edge.From.Name]
		if from != nil && !known[from.Ref()] {
			add(from, definitionMembers[edge.To.Name])
		}
	}
	return team.SetDefinedEdges(defined)
}

func (w *turnWatcher) modelPanes(live []staffingrex.Agent) []turntaking.PaneReading {
	var readings []turntaking.PaneReading
	for _, agent := range live {
		short := domainname.ShortIn(agent.Name, w.team.Observation()).String()
		if member := w.watch.Team().NamedMember(short); member != nil && member.Agent() != nil {
			_, reportsDone := agentcli.Lookup(agent.Kind).DoneReply()
			readings = append(readings, rexadapter.ReadPane(member.Agent().Ref(), agent.RexStatus(), agent.Seq, agent.StatusAt, reportsDone))
		}
	}
	return readings
}

func (w *turnWatcher) modelTell(launch *staffing.Launch, note turnfile.Tell, panes []staffing.PaneObservation) *turntaking.Tell {
	if note.OriginPane == "" {
		return note.Record(w.watch.Team(), staffing.AcceptedTellOrigin{})
	}
	origin, ok := launch.ResolveTellOrigin(staffing.PaneRef(note.OriginPane), panes)
	if !ok || origin.Member() != note.OriginMember {
		return nil
	}
	return note.Record(w.watch.Team(), origin)
}
