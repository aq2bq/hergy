package turntaking

import (
	"strings"
	"time"
)

// QuestionInput specifies the choices to present and how long to wait for input.
type QuestionInput struct {
	Choices []Answer
	Wait    time.Duration
}

func (q questionReader) Input() QuestionInput {
	members := q.Candidates()
	choices := make([]Answer, 0, len(members)+2)
	for _, member := range members {
		choices = append(choices, Answer{To: member})
	}
	choices = append(choices, Answer{Outside: true}, Answer{Nobody: true})
	return QuestionInput{Choices: choices, Wait: 5 * time.Second}
}

// BoxInput identifies the parties and messages for one input to the recipient.
type BoxInput struct {
	From, To Party
	Messages []Message
}

func (d boxDeliveryReader) Input() BoxInput {
	last := d.messages[len(d.messages)-1]
	return BoxInput{From: last.from, To: last.to, Messages: d.Messages()}
}

func (m messageReader) InputText() string {
	if m.delivery == DirectTell {
		return m.text
	}
	const handoffLines = 80
	lines := strings.Split(m.text, "\n")
	return strings.Join(lines[max(0, len(lines)-handoffLines):], "\n")
}
