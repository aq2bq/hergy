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

func (w *turnWatcher) turnRegistrations(launch *staffing.Launch, live []staffingrex.Agent) []staffing.Participation {
	configured := make([]domainname.MemberName, 0, len(w.graph.Members))
	for _, member := range w.graph.Members {
		configured = append(configured, member.Name)
	}
	observed := make([]staffing.PaneObservation, 0, len(live))
	for _, agent := range live {
		observed = append(observed, staffingrex.ObservedPane(agent.Name.String(), agent.PaneID.String()))
	}
	return launch.Participations(configured, observed)
}

func (w *turnWatcher) prepareTurnModel(launch *staffing.Launch, live []staffingrex.Agent, at time.Time) (bool, error) {
	return w.watch.Prepare(launch.Ref(), w.team.String(), w.turnRegistrations(launch, live), at)
}

func (w *turnWatcher) applyTurnEdges() bool {
	for _, member := range w.watch.Team().Members() {
		member.SetAnswerName(member.Ref().Name)
	}
	var defined []turntaking.Edge
	for _, edge := range w.graph.DefinedEdges {
		from, to := w.watch.Team().NamedMember(edge.From.Name), w.watch.Team().NamedMember(edge.To.Name)
		if from != nil && to != nil {
			defined = append(defined, turntaking.Edge{From: from.Party(), To: to.Party()})
		}
	}
	return w.watch.Team().SetDefinedEdges(defined)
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
