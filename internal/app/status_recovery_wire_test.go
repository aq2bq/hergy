package app

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/display/status"
	"github.com/aq2bq/hergy/internal/recovery"
	"github.com/aq2bq/hergy/internal/rexclient"
	"github.com/aq2bq/hergy/internal/rexclient/rexid"
	"github.com/aq2bq/hergy/internal/staffing"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
	"github.com/aq2bq/hergy/internal/turntaking"
	turnrex "github.com/aq2bq/hergy/internal/turntaking/rexadapter"
)

func TestStatusRecoveryKeepsPhaseAndReasonJSON(t *testing.T) {
	const member = "demo-lead"
	check := func(t *testing.T, run staffingfile.Reading, phase recovery.Phase, want string) {
		t.Helper()
		var record recovery.Record
		if phase.State != nil {
			record.Members = map[string]recovery.Phase{member: phase}
		}
		row := projectTestStatusRecovery("", true, record, run)
		got, err := json.Marshal(row.Recovery)
		if err != nil || string(got) != want {
			t.Errorf("recovery phase %+v = %s, %v, want %s", phase, got, err, want)
		}
	}
	for _, tc := range []struct {
		state recovery.PhaseState
		want  string
	}{
		{nil, `null`},
		{recovery.SettledPhase{}, `null`},
		{recovery.EndedPhase{}, `null`},
		{recovery.CheckingPhase{}, `{"phase":"checking"}`},
		{recovery.WaitingPhase{}, `{"phase":"waiting"}`},
		{recovery.RestartingPhase{}, `{"phase":"restarting"}`},
		{recovery.NeedsPersonPhase{Cause: recovery.ConversationUnavailable{Reason: recovery.NeedsPersonReason(recovery.NoConversation)}}, `{"phase":"needs-person","reason":"no-session"}`},
	} {
		check(t, staffingfile.Reading{}, recovery.Phase{State: tc.state}, tc.want)
	}
	r, driver, snapshot, _ := recoveryFixture(t)
	block, err := rexid.ParseBlock(string(driver.ref.Pane))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.store.ObserveRexTurn(snapshot.Run.Name(), string(driver.ref.Member.Launch), member, string(driver.ref.ID), "claude", block, "native-id"); err != nil {
		t.Fatal(err)
	}
	run, _, err := r.store.Read(snapshot.Run.Name())
	if err != nil {
		t.Fatal(err)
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
		check(t, run, recovery.Phase{State: recovery.WaitingPhase{LiveReading: recovery.LiveReading{Reason: recovery.WaitingReason(tc.reason)}}}, want)
	}
}

func projectTestStatusRecovery(report string, live bool, record recovery.Record, run staffingfile.Reading) status.Row {
	const member = "demo-lead"
	observation := turntaking.StatusObservation{
		Member: staffing.StatusMember{Name: member, Live: live},
		Report: report, Readiness: turnrex.ReadinessOf(rexclient.ParseStatus(report)),
		Recovery: statusRecovery(member, report, record, run, nil),
	}
	return status.Rows((turntaking.StatusRoster{Members: []turntaking.StatusObservation{observation}}).Read(time.Time{}))[0]
}
