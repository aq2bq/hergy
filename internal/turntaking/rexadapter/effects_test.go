package rexadapter

import (
	"bytes"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/turntaking"
)

func TestOutsideReasonsKeepWatcherLogAndMarks(t *testing.T) {
	if err := i18n.Init(); err != nil {
		t.Fatal(err)
	}
	const edge = "recipient -> the human: the turn went to the human (via codex)\n"
	at := time.Date(2026, 1, 1, 9, 10, 11, 0, time.UTC)
	for _, tc := range []struct {
		name   string
		reason turntaking.OutsideReason
		log    string
		mark   string
	}{
		{"no reason", "", edge, "✓"},
		{"silent", turntaking.Silent, "recipient stopped without writing a line; sender waits for the answer. nothing to hand on, so the turn is the human's (via codex)\n", "✗"},
		{"nobody", turntaking.Nobody, "recipient answered nobody; nothing to hand on, so the turn is the human's (via codex)\n", "✗"},
		{"unclear", turntaking.Unclear, "recipient's answer names no one party; the turn is the human's (via codex)\n", "✗"},
		{"unanswered", turntaking.Unanswered, edge, "✗"},
		{"delivery undelivered", turntaking.DeliveryUndelivered, edge, "✗"},
		{"recipient exited", turntaking.RecipientExited, edge, "✗"},
		{"end unconfirmed", turntaking.EndUnconfirmed, edge, "✗"},
		{"unknown reason in an existing file", turntaking.OutsideReason("older-reason"), edge, "✗"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var log bytes.Buffer
			band := NewBand("fixture", nil, nil, nil)
			effects := Effects{Log: &log, Band: band, Clock: func() time.Time { return at }}
			effects.toHuman("recipient", tc.reason, []string{"sender"}, " (via codex)")
			if got := log.String(); got != tc.log {
				t.Fatalf("log = %q, want %q", got, tc.log)
			}
			if got := band.eventsLine(120); got != " 09:10:11 recipient→human "+tc.mark {
				t.Fatalf("band = %q, want return mark %q", got, tc.mark)
			}
		})
	}
}
