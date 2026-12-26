package turntaking

import (
	"slices"
	"strings"
	"time"
)

// QuestionInput specifies the choices to present and how long to wait for input.
type QuestionInput struct {
	Choices []Party
	Wait    time.Duration
}

func (q questionReader) Input() QuestionInput {
	return QuestionInput{Choices: q.choices(), Wait: 5 * time.Second}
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
