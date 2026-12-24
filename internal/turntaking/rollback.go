package turntaking

// RollbackQuestion is the text and parties of a question the watcher has not
// asked yet. The old watcher cannot continue those questions.
type RollbackQuestion struct {
	Member  string   `json:"member"`
	Reply   string   `json:"reply"`
	Waiting []string `json:"waiting"`
}

// RollbackQuestions lists the queued questions to show before reverting to a
// watcher that only reads the legacy state.
func (t *Team) RollbackQuestions() []RollbackQuestion {
	var pending []RollbackQuestion
	for _, m := range t.members {
		for _, q := range m.waitingQuestions {
			entry := RollbackQuestion{Member: m.Name, Reply: q.turn.reply}
			for _, from := range q.Waiting() {
				entry.Waiting = append(entry.Waiting, from.Name)
			}
			pending = append(pending, entry)
		}
	}
	return pending
}
