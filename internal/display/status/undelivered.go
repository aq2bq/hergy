package status

import (
	"time"

	"github.com/aq2bq/hergy/internal/i18n"
)

// Undelivered is the status output for one recipient with outstanding messages.
type Undelivered struct {
	Member   string    `json:"member"`
	Count    int       `json:"count"`
	OldestAt time.Time `json:"oldest_at"`
	Reason   string    `json:"reason"`
}

// Text gives the age of the oldest message and the reason it is still waiting.
func (u Undelivered) Text(now time.Time) string {
	age := max(0, now.Sub(u.OldestAt).Truncate(time.Second))
	key := "status.undelivered_many"
	if u.Count == 1 {
		key = "status.undelivered_one"
	}
	return i18n.Tf(key, u.Member, u.Count, age, i18n.T("status.delivery."+string(u.Reason)))
}
