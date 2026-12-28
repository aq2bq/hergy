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
	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"
	"github.com/aq2bq/hergy/internal/turntaking"
)

const outsideTurnLabel = "human"

// Prompter delivers a question or message and observes the terminal receipt.
type Prompter interface {
	PromptWait(domainname.Target, i18n.AgentText, int) error
	ConfirmPrompt(domainname.Target, i18n.AgentText) error
}

// Effects makes the chosen Turn-taking effects visible and supplies the
// results of terminal input back to the same Team instance.
type Effects struct {
	Instance *turntaking.Instance
	Band     *Band
	Log      io.Writer
	Prompt   Prompter
	Target   func(short string) (domainname.Target, error)
	Recovery func(staffing.AgentRef) recovery.RecipientDisposition
	Clock    func() time.Time
	SendTeam func(turntaking.TeamReply) error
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
	switch outcome := result.Outcome.(type) {
	case turntaking.RestedOutcome:
		fmt.Fprint(w.Log, i18n.Tf("turns.rested", member, route))
		w.Band.Note(member, "", "⟲", w.Clock())
	case turntaking.ReturnedToOutsideOutcome:
		w.toHuman(member, outcome.Why, partyLabels(outcome.Waiting), route)
	case turntaking.AskedOutcome:
		w.Ask(member, outcome.Question, route)
	case turntaking.AnswerDeliveredOutcome:
		w.Deliver(outcome.Delivery, route)
	case turntaking.TeamAnswerOutcome:
		err := w.SendTeam(outcome.Reply)
		w.Instance.FinishTeamAnswer(result, err == nil)
		if err != nil {
			fmt.Fprintln(w.Log, outcome.Reply.Text)
			fmt.Fprint(w.Log, i18n.Tf("turns.to_human_undelivered", member, outcome.Reply.Address, err.Error()))
			w.Band.Note(member, outsideTurnLabel, "✗", w.Clock())
		} else {
			fmt.Fprint(w.Log, i18n.Tf("turns.boxed", member, outcome.Reply.Address, route))
			w.Band.Note(member, outcome.Reply.Address.String(), "→", w.Clock())
		}
	case turntaking.AnswerBoxedOutcome:
		from, to := outcome.Message.From().Label(), outcome.Message.To().Label()
		fmt.Fprint(w.Log, i18n.Tf("turns.boxed", from, to, route))
		w.Band.Note(from, to, "→", w.Clock())
	case turntaking.PassedOutcome, turntaking.EndUnseenOutcome, turntaking.QuestionBoxedOutcome, turntaking.QuestionUpdatedOutcome:
		// These transitions need no new input or watcher log line.
	}
}

func partyLabels(parties []turntaking.Party) []string {
	var labels []string
	for _, party := range parties {
		labels = append(labels, party.Label())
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
	input := question.Input()
	var candidates []string
	for _, choice := range input.Choices {
		switch choice {
		case turntaking.FromOutside(turntaking.Human):
			candidates = append(candidates, string(i18n.Handed("send.who_human")))
		case turntaking.NoOne():
			candidates = append(candidates, string(i18n.Handed("turns.nobody")))
		default:
			candidates = append(candidates, choice.Label())
		}
	}
	labels := partyLabels(question.Waiting())
	var waiting i18n.AgentText
	if len(labels) > 0 {
		waiting = i18n.Handedf("turns.waiting_for", strings.Join(labels, ", "))
	}
	choices := strings.Join(candidates, string(i18n.Handed("turns.or")))
	var text i18n.AgentText
	switch {
	case input.Parent != (turntaking.Party{}):
		text = i18n.Handedf("turns.question_parent", waiting, input.Parent.Label(), choices)
	case slices.Contains(input.Choices, turntaking.FromOutside(turntaking.Human)):
		text = i18n.Handedf("turns.question", waiting, choices)
	default:
		text = i18n.Handedf("turns.question_member", waiting, choices)
	}
	if err == nil {
		err = w.Prompt.PromptWait(target, text, int(input.Wait.Milliseconds()))
	}
	if staffingrex.Is(err, staffingrex.Busy) {
		w.Instance.RequeueQuestion(question)
		return
	}
	fmt.Fprint(w.Log, i18n.Tf("turns.asked", member, waitingText(labels), route))
	if err != nil {
		w.Instance.QuestionFailed(question, w.Clock())
		fmt.Fprint(w.Log, i18n.Tf("turns.to_human_unanswered", member, err.Error()))
	}
	w.Band.Note("", member, "?", w.Clock())
}

// Deliver puts the offered box batch into Rex and reports the receipt.
func (w Effects) Deliver(batch turntaking.BoxDelivery, route string) {
	if route != "" {
		route = i18n.Tf("turns.route_answer", route)
	}
	input := batch.Input()
	if input.FromTeam && w.Recovery != nil && w.Recovery(batch.Recipient()).ReplacementPending() {
		w.Instance.RequeueDelivery(batch)
		return
	}
	from, to := input.From.Label(), input.To.Label()
	w.promptBatch(batch, handoffText(input.Messages), from, to, route)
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
	switch w.Instance.ObserveDelivery(batch, observed, disposition, w.Clock()) {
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
		return i18n.Handedf("turns.handoff", from, from, m.InputText(), "")
	}
	parts := make([]string, 0, len(messages))
	for _, m := range messages {
		parts = append(parts, string(i18n.Handedf("turns.handoff_one_of_many", m.From().Label(), "", m.InputText())))
	}
	return i18n.Handedf("turns.handoff_many", len(messages), strings.Join(parts, "\n\n"))
}
