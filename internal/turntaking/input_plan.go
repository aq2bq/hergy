package turntaking

import (
	"slices"
	"strings"
	"time"
)

// QuestionInput specifies the choices to present and how long to wait for input.
type QuestionInput struct {
	Choices []Party
	Parent  Party // The default outside destination when the local human is unavailable.
	Wait    time.Duration
}

func (q *question) Input() QuestionInput {
	member := q.turn.agent.member
	parent := member.team.teamCandidates[member.ref].Parent
	input := QuestionInput{Choices: q.Candidates(), Wait: 5 * time.Second}
	switch {
	case !member.team.hasParent || member.team.DirectHumanActive():
		input.Choices = append(input.Choices, FromOutside(Human))
	case parent.teamParty():
		input.Parent = parent
		if !slices.Contains(input.Choices, parent) {
			input.Choices = append(input.Choices, parent)
		}
	}
	input.Choices = append(input.Choices, NoOne())
	return input
}

// BoxInput identifies the parties and messages for one input to the recipient.
type BoxInput struct {
	From, To Party
	Messages []Message
	FromTeam bool
}

func (d boxDeliveryReader) Input() BoxInput {
	last := d.messages[len(d.messages)-1]
	return BoxInput{From: last.from, To: last.to, Messages: d.Messages(),
		FromTeam: slices.ContainsFunc(d.messages, fromTeam)}
}

func (m messageReader) InputText() string {
	if m.delivery == DirectTell {
		return m.text
	}
	const handoffLines = 80
	lines := strings.Split(m.text, "\n")
	return strings.Join(lines[max(0, len(lines)-handoffLines):], "\n")
}
