package turntaking

import (
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/aq2bq/hergy/internal/staffing"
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
	candidates []Party
	state      QuestionState
}

func (q *question) Candidates() []Party { return slices.Clone(q.candidates) }

func (q *question) Waiting() []Party { return waitingParties(q.handoffs) }

var outsideWords = []string{"人間", "human", "外側", "outside"}
var nobodyWords = []string{"誰にも", "nobody", "no one", "none"}

// NamesOutside reports whether the spelling denotes the outside.
func NamesOutside(word string) bool {
	return slices.Contains(outsideWords, strings.ToLower(strings.TrimSpace(word)))
}

// readAnswer recognises a single choice, using the final line if the whole
// reply doesn't identify one.
func readAnswer(text string, choices []Party) Party {
	if answer := answerIn(text, choices); answer != (Party{}) {
		return answer
	}
	_, last, multiline := strings.Cut(strings.TrimRight(text, "\n \t"), "\n")
	if !multiline {
		return Party{}
	}
	lines := strings.Split(last, "\n")
	return answerIn(lines[len(lines)-1], choices)
}

var teamAddressWord = regexp.MustCompile(`(?:^|[^A-Za-z0-9_@/-])(@[A-Za-z0-9_/-]+)`)

func answerIn(text string, choices []Party) Party {
	text = strings.ToLower(text)
	if answer, addressed := teamAnswerIn(text, choices); addressed {
		return answer
	}
	var matches []Party
	for _, choice := range choices {
		if choice.matchesAnswer(text) {
			matches = append(matches, choice)
		}
	}
	if len(matches) != 1 {
		return Party{}
	}
	return matches[0]
}

func teamAnswerIn(text string, choices []Party) (Party, bool) {
	if !slices.ContainsFunc(choices, Party.teamParty) {
		return Party{}, false
	}
	words := teamAddressWord.FindAllStringSubmatch(text, -1)
	if len(words) == 0 {
		return Party{}, false
	}
	addresses := make(map[staffing.TeamAddress]bool, len(words))
	for _, word := range words {
		var address staffing.TeamAddress
		if err := address.UnmarshalText([]byte(word[1])); err == nil {
			addresses[address] = true
		}
	}
	var answer Party
	for _, choice := range choices {
		if addresses[choice.address] {
			if answer != (Party{}) {
				return Party{}, true
			}
			answer = choice
		}
	}
	return answer, true
}

func (p Party) matchesAnswer(text string) bool {
	switch p {
	case FromOutside(Human):
		return slices.ContainsFunc(outsideWords, func(word string) bool { return namesWord(text, word) })
	case NoOne():
		return slices.ContainsFunc(nobodyWords, func(word string) bool { return namesWord(text, word) })
	default:
		return namesWord(text, p.Label()) || (p.member != nil && namesWord(text, p.member.answerName))
	}
}

func namesWord(text, word string) bool {
	return word != "" && regexp.MustCompile(`(^|[^A-Za-z0-9_-])`+regexp.QuoteMeta(strings.ToLower(word))+`([^A-Za-z0-9_-]|$)`).MatchString(text)
}

func (q *question) readAnswer(reply string) Party {
	input := q.Input()
	if !input.Parent.teamParty() {
		return readAnswer(reply, input.Choices)
	}
	// Accept the old human spellings in replies and route them to the parent.
	answer := readAnswer(reply, append(input.Choices, FromOutside(Human)))
	if NamesOutside(reply) || answer == FromOutside(Human) {
		return input.Parent
	}
	return answer
}

func (t *Instance) answer(turn *turn, q *question, at time.Time) turnResult {
	turn.agent.member.question = nil
	q.state = QuestionAnswered
	waiting := q.Waiting()
	if tell := turn.tell; tell != nil {
		if tell.to.member == nil && !tell.to.teamParty() {
			return returnOutside(turn, q.handoffs, waiting, "", nil)
		}
		setHandoffs(q.handoffs, Passed)
		return turnResult{Turn: turn, Outcome: passedOutcome{Waiting: waiting}}
	}
	answer := q.readAnswer(turn.reply)
	switch {
	case answer.teamParty():
		return turnResult{Turn: turn, Outcome: teamAnswerOutcome{Question: q, Recipient: answer, At: at}}
	case answer.member != nil:
		if agent := answer.member.agent; agent != nil && agent.exitSettled {
			return returnOutside(turn, q.handoffs, waiting, RecipientExited, []string{q.turn.reply})
		}
		message := t.deliverAnswer(q, answer.member, at)
		if message == nil {
			return returnOutside(turn, q.handoffs, waiting, DeliveryUndelivered, []string{q.turn.reply})
		}
		if delivery := message.boxDelivery; delivery != nil {
			return turnResult{Turn: turn, Outcome: answerDeliveredOutcome{Question: q, Waiting: waiting, Message: message, Delivery: delivery}}
		}
		return turnResult{Turn: turn, Outcome: answerBoxedOutcome{Question: q, Waiting: waiting, Message: message}}
	case answer == FromOutside(Human):
		return returnOutside(turn, q.handoffs, waiting, "", []string{q.turn.reply})
	case answer == NoOne():
		return returnOutside(turn, q.handoffs, waiting, Nobody, nil)
	default:
		q.state = QuestionUnclear
		return returnOutside(turn, q.handoffs, waiting, Unclear, []string{turn.reply})
	}
}

// TeamReply contains the original reply and the selected outside participant.
type TeamReply struct {
	Address           staffing.TeamAddress
	Sender, Recipient staffing.MemberRef
	At                time.Time
	Text              string
}

// FinishTeamAnswer settles the handoff once the inbox submission is known.
func (t *Instance) FinishTeamAnswer(result *TurnResult, accepted bool) {
	turn := result.Turn.(turnReader).turn
	outcome := result.Outcome.(TeamAnswerOutcome)
	q := outcome.question
	at := outcome.Reply.At
	if !accepted {
		t.logTurnResult(returnOutside(turn, q.handoffs, q.Waiting(), DeliveryUndelivered, []string{q.turn.reply}), at)
		return
	}
	from, to := turn.agent.member.Party(), outcome.recipient
	h := t.newHandoff(from, to)
	h.state = Passed
	turn.tell = &tell{from: from, to: to, at: at, handoff: h}
	setHandoffs(q.handoffs, Passed)
	t.logTurnResult(turnResult{Turn: turn, Outcome: passedOutcome{Waiting: q.Waiting()}}, at)
}

func (t *Instance) requeueQuestion(q *question) {
	member := q.turn.agent.member
	if member.question != q {
		return
	}
	member.question = nil
	member.waitingQuestions = slices.Insert(member.waitingQuestions, 0, q)
	// The watcher has not saved the offered question as an asked fact yet.
	for i, entry := range slices.Backward(t.turnsLog) {
		fact, ok := entry.Fact.(turnResolvedFact)
		if !ok || fact.Turn != q.turn || !entry.At.Equal(q.askedAt) {
			continue
		}
		if _, asked := fact.Resolution.(askedResolution); asked {
			fact.Resolution = questionBoxedResolution{}
			t.turnsLog[i].Fact = fact
			break
		}
	}
	q.askedAt = time.Time{}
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
