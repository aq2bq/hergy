package app

import (
	"encoding/json"
	"testing"

	"github.com/aq2bq/hergy/internal/display/status"
	"github.com/aq2bq/hergy/internal/recovery"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
)

func TestStatusRecoveryKeepsPhaseAndReasonJSON(t *testing.T) {
	const member = "demo-lead"
	check := func(t *testing.T, phase recovery.Phase, want string) {
		t.Helper()
		row := withStatusRecovery(status.Row{Name: member, Live: true},
			recovery.Record{Members: map[string]recovery.Phase{member: phase}}, staffingfile.Reading{}, nil)
		got, err := json.Marshal(row.Recovery)
		if err != nil || string(got) != want {
			t.Errorf("recovery phase %+v = %s, %v, want %s", phase, got, err, want)
		}
	}
	for _, tc := range []struct {
		kind recovery.Kind
		on   recovery.Reason
		want string
	}{
		{"", "", `null`},
		{recovery.Settled, "", `null`},
		{recovery.Ended, "", `null`},
		{recovery.Checking, "", `{"phase":"checking"}`},
		{recovery.Waiting, "", `{"phase":"waiting"}`},
		{recovery.Restarting, "", `{"phase":"restarting"}`},
		{recovery.NeedsPerson, recovery.NoConversation, `{"phase":"needs-person","reason":"no-session"}`},
	} {
		check(t, recovery.Phase{Kind: tc.kind, On: tc.on}, tc.want)
	}
	for _, tc := range []struct {
		reason recovery.Reason
		wire   string
	}{
		{recovery.NoClassifier, ""},
		{recovery.Resting, "resting"},
		{recovery.UnsentText, "draft"},
		{recovery.BackgroundTask, "background-task"},
		{recovery.TurnRunning, "turn"},
		{recovery.Question, "question"},
		{recovery.CannotTellIdle, "unknown"},
		{recovery.RecentInput, "recent-input"},
		{recovery.NoObservation, "no-observation"},
		{recovery.MissingConversation, "missing-session"},
		{recovery.NoConversation, "no-session"},
		{recovery.AttemptsExhausted, "attempts-exhausted"},
		{"legacy-reason", "legacy-reason"},
	} {
		want := `{"phase":"waiting","session_id":"native-id"}`
		if tc.wire != "" {
			want = `{"phase":"waiting","reason":"` + tc.wire + `","session_id":"native-id"}`
		}
		check(t, recovery.Phase{Kind: recovery.Waiting, On: tc.reason, Conversation: "native-id"}, want)
	}
}
