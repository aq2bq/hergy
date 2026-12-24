package display

import (
	"testing"
	"time"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/turntaking"
)

func TestTurnReasonKeepsStatusAndActivityText(t *testing.T) {
	if err := i18n.Init(); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		reason       turntaking.OutsideReason
		wire, suffix string
	}{
		{"", "", ""},
		{turntaking.Silent, "silent", ": it stopped without writing a line"},
		{turntaking.Nobody, "nobody", ": it answered nobody"},
		{turntaking.Unclear, "unclear", ": its answer names no one party"},
		{turntaking.Unanswered, "unanswered", ": it could not be asked"},
		{turntaking.DeliveryUndelivered, "undelivered", ": the recipient never started"},
		{turntaking.RecipientExited, "recipient-exited", ": the recipient exited"},
		{turntaking.EndUnconfirmed, "end-unconfirmed", ": its turn ended without a completion report"},
		{"legacy-reason", "legacy-reason", "[[status.turn_why_legacy-reason]]"},
	} {
		reading := &turntaking.DisplayReading{
			Holder: "human", From: "lead", Why: string(tc.reason), Since: time.Unix(1, 0), OutsideHeld: true,
		}
		got, notice := StatusTurn(domainname.Observe("demo"), reading, true)
		status := "the human (from lead)" + tc.suffix
		if len(got) != 1 || got[0] != (Field{Label: "turn", Value: status}) || notice != "" {
			t.Errorf("status for %q = %v, %q, want the turn %q", tc.reason, got, notice, status)
		}
		tile := ActivityTurnFrom(reading)
		wantTile := ActivityTurn{Holder: "human", From: "lead", Why: tc.wire, Text: "turn: " + status}
		if tile == nil || *tile != wantTile {
			t.Errorf("activity tile for %q = %+v, want %+v", tc.reason, tile, wantTile)
		}
		meaning, ok := reading.Meaning()
		if !ok {
			t.Fatalf("missing turn meaning for %q", tc.reason)
		}
		if line, want := ActivityTurnText(meaning), "turn: "+status; line != want {
			t.Errorf("activity for %q = %q, want %q", tc.reason, line, want)
		}
	}
}
