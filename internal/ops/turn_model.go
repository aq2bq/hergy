package ops

import (
	"cmp"
	"slices"
	"time"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	observedname "github.com/aq2bq/hergy/internal/ops/internal/name"
	"github.com/aq2bq/hergy/internal/ops/internal/runningstate"
	"github.com/aq2bq/hergy/internal/ops/internal/terminal"
	"github.com/aq2bq/hergy/internal/ops/internal/turns"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/turntaking"
	"github.com/aq2bq/hergy/internal/turntaking/rexadapter"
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
		legacy = turntaking.LegacyState{Team: w.team.String(), Holder: turns.Human}
	}
	legacy.Roster = turntaking.LegacyRoster{Launch: staffing.LaunchRef(w.generation.String()), Name: w.team.String(), Members: roster, ReadAt: at}
	model, err := turntaking.ImportLegacy(legacy)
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
	for _, edge := range w.graph.DefinedEdges {
		from, to := w.model.NamedMember(edge.From.Name), w.model.NamedMember(edge.To.Name)
		if from != nil && to != nil {
			defined = append(defined, turntaking.Edge{From: from.Party(), To: to.Party()})
		}
	}
	return w.model.SetDefinedEdges(defined)
}

func (w *turnWatcher) modelPanes(now []turns.Agent) []turntaking.PaneReading {
	var readings []turntaking.PaneReading
	for _, row := range now {
		if m := w.model.NamedMember(row.Name); m != nil && m.Agent() != nil {
			readings = append(readings, rexadapter.ReadPane(m.Agent().Ref(), row.Status, row.Seq, row.StatusAt, row.DoneCloses))
		}
	}
	return readings
}

func (w *turnWatcher) modelTell(run runningstate.State, note turns.Tell, panes []staffing.PaneObservation) *turntaking.Tell {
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

func (w *turnWatcher) modelAction(effect turntaking.PaneEffect) (turns.Action, bool) {
	short := domainname.ShortIn(observedname.Observe(effect.Agent.Member.Name), w.team.Observation()).String()
	action := turns.Action{From: short}
	switch {
	case effect.Dropped:
		action.Kind, action.Source = turns.Dropped, effect.Source
	case effect.OutsideStart:
		action.Kind, action.From, action.To = turns.Started, turns.Human, short
	case effect.Delivery != nil:
		return modelDelivery(effect.Delivery), true
	case effect.Completion != nil:
		return modelCompletion(effect.Completion, short, effect.Source)
	default:
		return turns.Action{}, false
	}
	return action, true
}

func memberLabels(members []*turntaking.Member) []string {
	var labels []string
	for _, m := range members {
		labels = append(labels, m.Name)
	}
	return labels
}

func modelDelivery(delivery turntaking.BoxDelivery) turns.Action {
	action := turns.Action{Kind: turns.Deliver, ModelDelivery: delivery}
	for _, msg := range delivery.Messages() {
		action.From, action.To = msg.From().Label(), msg.To().Label()
		action.Messages = append(action.Messages, modelMessage(msg))
	}
	return action
}

func modelMessage(msg turntaking.Message) turns.Message {
	return turns.Message{From: msg.From().Label(), At: msg.At(), Text: msg.Text(), Direct: msg.Delivery() == turntaking.DirectTell}
}

func modelCompletion(result *turntaking.TurnResult, member, source string) (turns.Action, bool) {
	action := turns.Action{From: member, Waiting: memberLabels(result.Waiting)}
	switch result.Kind {
	case turntaking.TurnRested:
		action.Kind = turns.Rested
	case turntaking.TurnPassed:
		action.Kind = turns.Passed
	case turntaking.TurnReturnedToOutside:
		action.Kind, action.Why = turns.ToHuman, string(result.Why)
		for _, text := range result.Text {
			action.Messages = append(action.Messages, turns.Message{From: member, Text: text})
		}
	case turntaking.TurnAsked:
		action.Kind, action.To, action.From = turns.Ask, member, ""
		action.Candidates, action.ModelQuestion = memberLabels(result.Question.Candidates()), result.Question
	case turntaking.AnswerDelivered:
		action = modelDelivery(result.Delivery)
	case turntaking.AnswerBoxed:
		action.Kind, action.To = turns.Box, result.Message.To().Label()
		action.Messages = []turns.Message{modelMessage(result.Message)}
	default:
		return turns.Action{}, false
	}
	if source != "" {
		action.Route, action.Source = turns.RouteSignal, source
	} else if result.Turn != nil && result.Turn.End().Route == turntaking.LateStopInference {
		action.Route = turns.RouteLate
	}
	return action, true
}

func projectTurnState(t *turntaking.Team, name string) *turns.State {
	view := t.LegacyProjection(name)
	return &view
}
