package ops

import (
	"fmt"
	"slices"
	"strings"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
	observedname "github.com/aq2bq/hergy/internal/ops/internal/name"
	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"

	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/turntaking"
)

const outsideTurnLabel = "human"

func turnMemberLabel(ref staffing.AgentRef, team domainname.Seen) string {
	return domainname.ShortIn(observedname.Observe(ref.Member.Name), team).String()
}

func (w *turnWatcher) tellRecorded(tell *turntaking.Tell) {
	from, to := tell.From.Label(), tell.To.Label()
	fmt.Fprint(w.out, i18n.Tf("turns.told", spokenParty(from), spokenParty(to)))
	if to != outsideTurnLabel {
		w.band.note(from, to, "→", w.clock())
	}
}

func spokenParty(label string) string {
	if label == outsideTurnLabel {
		return i18n.T("send.who_human")
	}
	return label
}

func (w *turnWatcher) act(effect turntaking.PaneEffect) {
	member := turnMemberLabel(effect.Agent, w.team.Observation())
	switch {
	case effect.Dropped:
		fmt.Fprint(w.out, i18n.Tf("turns.dropped", member, effect.Source))
		w.band.note(member, "", "✗", w.clock())
	case effect.OutsideStart:
		fmt.Fprint(w.out, i18n.Tf("turns.started", member))
		w.band.note(outsideTurnLabel, member, "→", w.clock())
	case effect.Delivery != nil:
		w.deliver(effect.Delivery, "")
	case effect.Completion != nil:
		w.completeTurn(member, effect.Source, effect.Completion)
	}
}

func (w *turnWatcher) completeTurn(member, source string, result *turntaking.TurnResult) {
	var route string
	if source != "" {
		route = i18n.Tf("turns.route_signal", source)
	}
	switch result.Kind {
	case turntaking.TurnRested:
		fmt.Fprint(w.out, i18n.Tf("turns.rested", member, route))
		w.band.note(member, "", "⟲", w.clock())
	case turntaking.TurnReturnedToOutside:
		w.toHuman(member, result.Why, memberLabels(result.Waiting), route)
	case turntaking.TurnAsked:
		w.ask(member, result.Question, route)
	case turntaking.AnswerDelivered:
		w.deliver(result.Delivery, route)
	case turntaking.AnswerBoxed:
		from, to := result.Message.From().Label(), result.Message.To().Label()
		fmt.Fprint(w.out, i18n.Tf("turns.boxed", from, to, route))
		w.band.note(from, to, "→", w.clock())
	case turntaking.TurnPassed, turntaking.TurnEndUnseen, turntaking.QuestionBoxed, turntaking.QuestionUpdated:
		// These transitions need no new input or watcher log line.
	}
}

func memberLabels(members []*turntaking.Member) []string {
	var labels []string
	for _, member := range members {
		labels = append(labels, member.Name)
	}
	return labels
}

func (w *turnWatcher) toHuman(member string, why turntaking.OutsideReason, waiting []string, route string) {
	switch why {
	case turntaking.Silent:
		fmt.Fprint(w.out, i18n.Tf("turns.to_human_silent", member, waitingText(waiting), route))
	case turntaking.Nobody:
		fmt.Fprint(w.out, i18n.Tf("turns.to_human_nobody", member, route))
	case turntaking.Unclear:
		fmt.Fprint(w.out, i18n.Tf("turns.to_human_unclear", member, route))
	default:
		fmt.Fprint(w.out, i18n.Tf("turns.to_human_edge", member, route))
	}
	mark := "✓"
	if why != "" {
		mark = "✗"
	}
	w.band.note(member, outsideTurnLabel, mark, w.clock())
}

func waitingText(waiting []string) string {
	if len(waiting) == 0 {
		return ""
	}
	return i18n.Tf("turns.waiting_for", strings.Join(waiting, ", "))
}

func (w *turnWatcher) ask(member string, question turntaking.Question, route string) {
	target, err := w.target(member)
	candidates := append(memberLabels(question.Candidates()), string(i18n.Handed("send.who_human")), string(i18n.Handed("turns.nobody")))
	waitingMembers := memberLabels(question.Waiting())
	var waiting i18n.AgentText
	if len(waitingMembers) > 0 {
		waiting = i18n.Handedf("turns.waiting_for", strings.Join(waitingMembers, ", "))
	}
	text := i18n.Handedf("turns.question", waiting, strings.Join(candidates, string(i18n.Handed("turns.or"))))
	fmt.Fprint(w.out, i18n.Tf("turns.asked", member, waitingText(waitingMembers), route))
	if err == nil {
		err = w.terminal.PromptWait(target, text, deliverWaitMS)
	}
	if err != nil {
		w.model.QuestionFailed(question, w.clock())
		fmt.Fprint(w.out, i18n.Tf("turns.to_human_unanswered", member, err.Error()))
	}
	w.band.note("", member, "?", w.clock())
}

func (w *turnWatcher) deliver(batch turntaking.BoxDelivery, route string) {
	if route != "" {
		route = i18n.Tf("turns.route_answer", route)
	}
	messages := batch.Messages()
	last := messages[len(messages)-1]
	from, to := last.From().Label(), last.To().Label()
	w.promptBatch(batch, handoffText(messages), from, to, route)
	w.band.note(from, to, "→", w.clock())
}

func (w *turnWatcher) promptBatch(batch turntaking.BoxDelivery, text i18n.AgentText, from, to, route string) {
	target, err := w.target(to)
	if err == nil {
		err = w.terminal.ConfirmPrompt(target, text)
	}
	observed := deliveryObservation(err)
	recovering := observed == turntaking.InputRecipientGone && target != nil && w.recovering(target.String())
	switch w.model.ObserveDelivery(batch, observed, recovering, w.clock()) {
	case turntaking.Delivered:
		fmt.Fprint(w.out, i18n.Tf("turns.delivered", from, to, strings.Count(string(text), "\n")+1, route))
	case turntaking.Undelivered:
		if observed == turntaking.InputUnconfirmed {
			fmt.Fprintln(w.out, text)
		}
		fmt.Fprint(w.out, i18n.Tf("turns.to_human_undelivered", from, to, err.Error()))
	case turntaking.Boxed, turntaking.Submitted, turntaking.MessageRemoved:
	}
}

func deliveryObservation(err error) turntaking.DeliveryObservation {
	switch {
	case err == nil:
		return turntaking.InputConfirmed
	case staffingrex.Is(err, staffingrex.NoStatus):
		return turntaking.InputWithoutStatus
	case staffingrex.Is(err, staffingrex.NotReady):
		return turntaking.InputNotReady
	case staffingrex.Is(err, staffingrex.Gone):
		return turntaking.InputRecipientGone
	case staffingrex.Is(err, staffingrex.Unconfirmed):
		return turntaking.InputUnconfirmed
	default:
		return turntaking.InputFailed
	}
}

// handoffText describes each reply; a tell already has its own message text.
func handoffText(messages []turntaking.Message) i18n.AgentText {
	if slices.ContainsFunc(messages, func(m turntaking.Message) bool { return m.Delivery() == turntaking.DirectTell }) {
		parts := make([]string, 0, len(messages))
		for _, m := range messages {
			if m.Delivery() == turntaking.DirectTell {
				parts = append(parts, m.Text())
			} else {
				parts = append(parts, string(handoffText([]turntaking.Message{m})))
			}
		}
		return i18n.AgentText(strings.Join(parts, "\n\n"))
	}
	if len(messages) == 1 {
		m := messages[0]
		from := m.From().Label()
		return i18n.Handedf("turns.handoff", from, from, lastLines(m.Text(), handoffLines), "")
	}
	parts := make([]string, 0, len(messages))
	for _, m := range messages {
		parts = append(parts, string(i18n.Handedf("turns.handoff_one_of_many", m.From().Label(), "", lastLines(m.Text(), handoffLines))))
	}
	return i18n.Handedf("turns.handoff_many", len(messages), strings.Join(parts, "\n\n"))
}

func lastLines(text string, n int) string {
	lines := strings.Split(text, "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}
