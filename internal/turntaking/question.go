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
	result := turnResult{Turn: turn, Question: q, Waiting: q.Waiting()}
	if tell := turn.tell; tell != nil {
		if tell.to.member == nil {
			return returnOutside(result, q.handoffs, "")
		}
		setHandoffs(q.handoffs, Passed)
		result.Kind = TurnPassed
		return result
	}
	answer := ReadAnswer(turn.reply, q.candidates, func(candidate *Member) string { return candidate.answerName })
	switch {
	case answer.To != nil:
		if agent := answer.To.agent; agent != nil && agent.exitSettled {
			result.Text = []string{q.turn.reply}
			return returnOutside(result, q.handoffs, RecipientExited)
		}
		message := t.deliverAnswer(q, answer.To, at)
		if message == nil {
			result.Text = []string{q.turn.reply}
			return returnOutside(result, q.handoffs, DeliveryUndelivered)
		}
		result.Delivery, result.Message = message.boxDelivery, message
		result.Kind = AnswerDelivered
		if result.Delivery == nil {
			result.Kind = AnswerBoxed
		}
		return result
	case answer.Outside:
		result.Text = []string{q.turn.reply}
		return returnOutside(result, q.handoffs, "")
	case answer.Nobody:
		return returnOutside(result, q.handoffs, Nobody)
	default:
		q.state = QuestionUnclear
		result.Text = []string{turn.reply}
		return returnOutside(result, q.handoffs, Unclear)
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
	t.turnsLog = append(t.turnsLog, turnLogEntry{Kind: QuestionFailed, At: at, Turn: q.turn})
}

func (t *Instance) abandonQuestion(q *question) {
	q.state = QuestionUnanswered
	for receipt := range t.hookReplies {
		if receipt.Agent == q.turn.agent.ref && receipt.Fact.At.Equal(q.turn.end.At) && receipt.Fact.Text == q.turn.reply {
			t.hookReplies[receipt] = ReplyOutside
		}
	}
}
