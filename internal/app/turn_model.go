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
	teamInstance := w.watch.Instance()
	for _, member := range teamInstance.Members() {
		member.SetAnswerName(member.Ref().Name)
	}
	return teamInstance.SetRegisteredTurnEdges(launch.TurnEdges(w.graph.DefinedEdges))
}

func (w *turnWatcher) modelPanes(live []staffingrex.Agent) []turntaking.PaneReading {
	var readings []turntaking.PaneReading
	for _, agent := range live {
		short := domainname.ShortIn(agent.Name, w.team.Observation()).String()
		if member := w.watch.Instance().NamedMember(short); member != nil && member.Agent() != nil {
			_, reportsDone := agentcli.Lookup(agent.Kind).DoneReply()
			readings = append(readings, rexadapter.ReadPane(member.Agent().Ref(), agent.RexStatus(), agent.Seq, agent.StatusAt, reportsDone))
		}
	}
	return readings
}

func (w *turnWatcher) modelTell(launch *staffing.Launch, note turnfile.Tell, panes []staffing.PaneObservation) *turntaking.Tell {
	if note.OriginPane == "" {
		return note.Record(w.watch.Instance(), staffing.AcceptedTellOrigin{})
	}
	origin, ok := launch.ResolveTellOrigin(staffing.PaneRef(note.OriginPane), panes)
	if !ok || origin.Member() != note.OriginMember {
		return nil
	}
	return note.Record(w.watch.Instance(), origin)
}
