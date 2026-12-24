package rexadapter

import (
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/recovery"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/turntaking"
)

const (
	outsideTurnLabel = "human"
	handoffLines     = 80
	deliverWaitMS    = 5000
)

// Prompter delivers a question or message and observes the terminal receipt.
type Prompter interface {
	PromptWait(domainname.Target, i18n.AgentText, int) error
	ConfirmPrompt(domainname.Target, i18n.AgentText) error
}

// Effects makes the chosen Turn-taking effects visible and supplies the
// results of terminal input back to the same Team.
type Effects struct {
	Team     *turntaking.Team
	Band     *Band
	Log      io.Writer
	Prompt   Prompter
	Target   func(short string) (domainname.Target, error)
	Recovery func(staffing.AgentRef) recovery.RecipientDisposition
	Clock    func() time.Time
}

// TellRecorded renders the accepted tell.
func (w Effects) TellRecorded(tell *turntaking.Tell) {
	from, to := tell.From.Label(), tell.To.Label()
	fmt.Fprint(w.Log, i18n.Tf("turns.told", spokenParty(from), spokenParty(to)))
	if to != outsideTurnLabel {
		w.Band.Note(from, to, "→", w.Clock())
	}
}

func spokenParty(label string) string {
	if label == outsideTurnLabel {
		return i18n.T("send.who_human")
	}
	return label
}

// Perform renders a model effect and performs its terminal action.
func (w Effects) Perform(member string, effect turntaking.PaneEffect) {
	switch {
	case effect.Dropped:
		fmt.Fprint(w.Log, i18n.Tf("turns.dropped", member, effect.Source))
		w.Band.Note(member, "", "✗", w.Clock())
	case effect.OutsideStart:
		fmt.Fprint(w.Log, i18n.Tf("turns.started", member))
		w.Band.Note(outsideTurnLabel, member, "→", w.Clock())
	case effect.Delivery != nil:
		w.Deliver(effect.Delivery, "")
	case effect.Completion != nil:
		w.completeTurn(member, effect.Source, effect.Completion)
	}
}

func (w Effects) completeTurn(member, source string, result *turntaking.TurnResult) {
	var route string
	if source != "" {
		route = i18n.Tf("turns.route_signal", source)
	}
	switch result.Kind {
	case turntaking.TurnRested:
		fmt.Fprint(w.Log, i18n.Tf("turns.rested", member, route))
		w.Band.Note(member, "", "⟲", w.Clock())
	case turntaking.TurnReturnedToOutside:
		w.toHuman(member, result.Why, memberLabels(result.Waiting), route)
	case turntaking.TurnAsked:
		w.Ask(member, result.Question, route)
	case turntaking.AnswerDelivered:
		w.Deliver(result.Delivery, route)
	case turntaking.AnswerBoxed:
		from, to := result.Message.From().Label(), result.Message.To().Label()
		fmt.Fprint(w.Log, i18n.Tf("turns.boxed", from, to, route))
		w.Band.Note(from, to, "→", w.Clock())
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

func (w Effects) toHuman(member string, why turntaking.OutsideReason, waiting []string, route string) {
	switch why {
	case turntaking.Silent:
		fmt.Fprint(w.Log, i18n.Tf("turns.to_human_silent", member, waitingText(waiting), route))
	case turntaking.Nobody:
		fmt.Fprint(w.Log, i18n.Tf("turns.to_human_nobody", member, route))
	case turntaking.Unclear:
		fmt.Fprint(w.Log, i18n.Tf("turns.to_human_unclear", member, route))
	default:
		fmt.Fprint(w.Log, i18n.Tf("turns.to_human_edge", member, route))
	}
	mark := "✓"
	if why != "" {
		mark = "✗"
	}
	w.Band.Note(member, outsideTurnLabel, mark, w.Clock())
}

func waitingText(waiting []string) string {
	if len(waiting) == 0 {
		return ""
	}
	return i18n.Tf("turns.waiting_for", strings.Join(waiting, ", "))
}

// Ask prompts a member with the question chosen by Turn-taking.
func (w Effects) Ask(member string, question turntaking.Question, route string) {
	target, err := w.Target(member)
	candidates := append(memberLabels(question.Candidates()), string(i18n.Handed("send.who_human")), string(i18n.Handed("turns.nobody")))
	waitingMembers := memberLabels(question.Waiting())
	var waiting i18n.AgentText
	if len(waitingMembers) > 0 {
		waiting = i18n.Handedf("turns.waiting_for", strings.Join(waitingMembers, ", "))
	}
	text := i18n.Handedf("turns.question", waiting, strings.Join(candidates, string(i18n.Handed("turns.or"))))
	fmt.Fprint(w.Log, i18n.Tf("turns.asked", member, waitingText(waitingMembers), route))
	if err == nil {
		err = w.Prompt.PromptWait(target, text, deliverWaitMS)
	}
	if err != nil {
		w.Team.QuestionFailed(question, w.Clock())
		fmt.Fprint(w.Log, i18n.Tf("turns.to_human_unanswered", member, err.Error()))
	}
	w.Band.Note("", member, "?", w.Clock())
}

// Deliver puts the offered box batch into Rex and reports the receipt.
func (w Effects) Deliver(batch turntaking.BoxDelivery, route string) {
	if route != "" {
		route = i18n.Tf("turns.route_answer", route)
	}
	messages := batch.Messages()
	last := messages[len(messages)-1]
	from, to := last.From().Label(), last.To().Label()
	w.promptBatch(batch, handoffText(messages), from, to, route)
	w.Band.Note(from, to, "→", w.Clock())
}

func (w Effects) promptBatch(batch turntaking.BoxDelivery, text i18n.AgentText, from, to, route string) {
	target, err := w.Target(to)
	if err == nil {
		err = w.Prompt.ConfirmPrompt(target, text)
	}
	observed := DeliveryObservation(err)
	var disposition recovery.RecipientDisposition
	if observed == turntaking.InputRecipientGone && target != nil && w.Recovery != nil {
		disposition = w.Recovery(batch.Recipient())
	}
	switch w.Team.ObserveDelivery(batch, observed, disposition, w.Clock()) {
	case turntaking.Delivered:
		fmt.Fprint(w.Log, i18n.Tf("turns.delivered", from, to, strings.Count(string(text), "\n")+1, route))
	case turntaking.Undelivered:
		if observed == turntaking.InputUnconfirmed {
			fmt.Fprintln(w.Log, text)
		}
		fmt.Fprint(w.Log, i18n.Tf("turns.to_human_undelivered", from, to, err.Error()))
	case turntaking.Boxed, turntaking.Submitted, turntaking.MessageRemoved:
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
