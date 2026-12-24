package ops

import (
	"cmp"
	"slices"
	"time"

	"github.com/aq2bq/hergy/internal/agentcli"
	domainname "github.com/aq2bq/hergy/internal/domain/name"
	observedname "github.com/aq2bq/hergy/internal/ops/internal/name"
	"github.com/aq2bq/hergy/internal/ops/internal/runningstate"
	"github.com/aq2bq/hergy/internal/ops/internal/terminal"
	"github.com/aq2bq/hergy/internal/ops/internal/turns"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/turntaking"
	"github.com/aq2bq/hergy/internal/turntaking/rexadapter"
	turnfile "github.com/aq2bq/hergy/internal/turntaking/statefile"
)

// turnRegistrations combines Staffing's saved registrations and the watcher
// roster. Rex-only members are observable before their registration is saved.
func (w *turnWatcher) turnRegistrations(run runningstate.State, live []terminal.Agent) []turntaking.Participation {
	launch := run.Staffing()
	names := map[string]string{}
	hirers := map[string]string{}
	for _, m := range w.graph.Members {
		short := m.Name.String()
		names[short] = domainname.RunningNames(w.team.Ref()).Member(m.Name)
	}
	for _, worker := range run.Workers() {
		short := domainname.ShortIn(observedname.Observe(worker.Name), w.team.Observation()).String()
		names[short], hirers[short] = worker.Name, worker.From
	}
	panes := map[string]staffing.PaneRef{}
	for _, agent := range live {
		short := domainname.ShortIn(agent.Name, w.team.Observation()).String()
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

func (w *turnWatcher) prepareTurnModel(run runningstate.State, live []terminal.Agent, at time.Time) (bool, error) {
	roster := w.turnRegistrations(run, live)
	if w.model != nil && w.model.Launch() == staffing.LaunchRef(w.generation.String()) {
		return w.model.SetRoster(roster, at), nil
	}
	legacy := *w.state
	if w.model != nil {
		legacy = turnfile.LegacyState{Team: w.team.String(), Holder: turns.Human}
	}
	legacy.Roster = turnfile.LegacyRoster{Launch: staffing.LaunchRef(w.generation.String()), Name: w.team.String(), Members: roster, ReadAt: at}
	model, err := turnfile.ImportLegacy(legacy)
	if err != nil {
		return false, err
	}
	w.model = model
	return true, nil
}

func (w *turnWatcher) applyTurnEdges() bool {
	for _, member := range w.model.Members() {
		member.SetAnswerName(member.Ref().Name)
	}
	var defined []turntaking.Edge
	for _, edge := range w.graph.Turns {
		from, to := w.model.NamedMember(edge.From.Name), w.model.NamedMember(edge.To.Name)
		if from != nil && to != nil {
			defined = append(defined, turntaking.Edge{From: from.Party(), To: to.Party()})
		}
	}
	return w.model.SetDefinedEdges(defined)
}

func (w *turnWatcher) modelPanes(live []terminal.Agent) []turntaking.PaneReading {
	var readings []turntaking.PaneReading
	for _, agent := range live {
		short := domainname.ShortIn(agent.Name, w.team.Observation()).String()
		w.names[short] = agent.Name
		if member := w.model.NamedMember(short); member != nil && member.Agent() != nil {
			_, reportsDone := agentcli.Lookup(agent.Kind).DoneReply()
			readings = append(readings, rexadapter.ReadPane(member.Agent().Ref(), agent.Status, agent.Seq, agent.StatusAt, reportsDone))
		}
	}
	return readings
}

func (w *turnWatcher) modelTell(run runningstate.State, note turnfile.Tell, panes []staffing.PaneObservation) *turntaking.Tell {
	if note.OriginPane == "" {
		return w.model.RecordLegacyTell(note.From, note.To, note.Body, note.At, note.Body != "")
	}
	origin, ok := run.ResolveTellOrigin(staffing.PaneRef(note.OriginPane), panes)
	if !ok || origin.Member() != note.OriginMember {
		return nil
	}
	to := turntaking.FromOutside(turntaking.Human)
	if note.To != turns.Human {
		member := w.model.NamedMember(note.To)
		if member == nil {
			return nil
		}
		to = member.Party()
	}
	return w.model.RecordTell(origin, to, note.Body, note.At, note.Body != "")
}

func projectTurnState(t *turntaking.Team, name string) *turns.State {
	view := turnfile.ProjectLegacy(t, name)
	return &view
}
