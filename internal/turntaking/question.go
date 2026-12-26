package turntaking

import (
	"regexp"
	"slices"
	"strings"
	"time"
)

// QuestionState tracks the handoff question from asking through its answer.
type QuestionState uint8

// Question states track the outcomes of asking a member.
const (
	// QuestionAsked and the remaining states describe a question and its outcomes.
	QuestionAsked QuestionState = iota
	QuestionAnswered
	QuestionUnclear
	QuestionUnanswered
)

type question struct {
	askedAt    time.Time
	turn       *turn
	handoffs   []*handoff
	candidates []*Member
	state      QuestionState
}

func (q *question) Waiting() []*Member { return waitingMembers(q.handoffs) }

// Answer identifies the named destination for a pending reply.
type Answer struct {
	To      *Member
	Outside bool
	Nobody  bool
}

var outsideWords = []string{"人間", "human", "外側", "outside"}
var nobodyWords = []string{"誰にも", "nobody", "no one", "none"}

// NamesOutside reports whether the spelling denotes the outside.
func NamesOutside(word string) bool {
	return slices.Contains(outsideWords, strings.ToLower(strings.TrimSpace(word)))
}

// ReadAnswer recognises one candidate or an outside/nobody answer. Alias is
// an optional name supplied by the input boundary for each candidate.
func ReadAnswer(text string, candidates []*Member, alias func(*Member) string) Answer {
	if answer := answerIn(text, candidates, alias); answer != (Answer{}) {
		return answer
	}
	_, last, multiline := strings.Cut(strings.TrimRight(text, "\n \t"), "\n")
	if !multiline {
		return Answer{}
	}
	lines := strings.Split(last, "\n")
	return answerIn(lines[len(lines)-1], candidates, alias)
}

func answerIn(text string, candidates []*Member, alias func(*Member) string) Answer {
	var matches []Answer
	text = strings.ToLower(text)
	for _, c := range candidates {
		if namesWord(text, c.Name) || (alias != nil && namesWord(text, alias(c))) {
			matches = append(matches, Answer{To: c})
		}
	}
	if slices.ContainsFunc(outsideWords, func(word string) bool { return namesWord(text, word) }) {
		matches = append(matches, Answer{Outside: true})
	}
	if slices.ContainsFunc(nobodyWords, func(word string) bool { return namesWord(text, word) }) {
		matches = append(matches, Answer{Nobody: true})
	}
	if len(matches) != 1 {
		return Answer{}
	}
	return matches[0]
}

func namesWord(text, word string) bool {
	return word != "" && regexp.MustCompile(`(^|[^A-Za-z0-9_-])`+regexp.QuoteMeta(strings.ToLower(word))+`([^A-Za-z0-9_-]|$)`).MatchString(text)
}

func (t *Instance) answer(turn *turn, q *question, at time.Time) turnResult {
	turn.agent.member.question = nil
	q.state = QuestionAnswered
	waiting := q.Waiting()
	if tell := turn.tell; tell != nil {
		if tell.to.member == nil {
			return returnOutside(turn, q.handoffs, waiting, "", nil)
		}
		setHandoffs(q.handoffs, Passed)
		return turnResult{Turn: turn, Outcome: passedOutcome{Waiting: waiting}}
	}
	answer := ReadAnswer(turn.reply, q.candidates, func(candidate *Member) string { return candidate.answerName })
	switch {
	case answer.To != nil:
		if agent := answer.To.agent; agent != nil && agent.exitSettled {
			return returnOutside(turn, q.handoffs, waiting, RecipientExited, []string{q.turn.reply})
		}
		message := t.deliverAnswer(q, answer.To, at)
		if message == nil {
			return returnOutside(turn, q.handoffs, waiting, DeliveryUndelivered, []string{q.turn.reply})
		}
		if delivery := message.boxDelivery; delivery != nil {
			return turnResult{Turn: turn, Outcome: answerDeliveredOutcome{Question: q, Waiting: waiting, Message: message, Delivery: delivery}}
		}
		return turnResult{Turn: turn, Outcome: answerBoxedOutcome{Question: q, Waiting: waiting, Message: message}}
	case answer.Outside:
		return returnOutside(turn, q.handoffs, waiting, "", []string{q.turn.reply})
	case answer.Nobody:
		return returnOutside(turn, q.handoffs, waiting, Nobody, nil)
	default:
		q.state = QuestionUnclear
		return returnOutside(turn, q.handoffs, waiting, Unclear, []string{turn.reply})
	}
}

func (t *Instance) questionFailed(q *question, at time.Time) {
	member := q.turn.agent.member
	if member.question != q {
		return
	}
	member.question = nil
	q.state = QuestionUnanswered
	setHandoffs(q.handoffs, ReturnedToOutside)
	t.turnsLog = append(t.turnsLog, turnLogEntry{At: at, Fact: questionFailedFact{Turn: q.turn}})
}

func (t *Instance) abandonQuestion(q *question) {
	q.state = QuestionUnanswered
	for receipt := range t.hookReplies {
		if receipt.Agent == q.turn.agent.ref && receipt.Fact.At.Equal(q.turn.end.At) && receipt.Fact.Text == q.turn.reply {
			t.hookReplies[receipt] = ReplyOutside
		}
	}
}
