package display

import (
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/recovery"
	"github.com/aq2bq/hergy/internal/staffing"
)

func TestRecoveryPhaseText(t *testing.T) {
	if err := i18n.Init(); err != nil {
		t.Fatal(err)
	}
	if err := i18n.Use("ja"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := i18n.Use(i18n.Fallback); err != nil {
			t.Error(err)
		}
	})
	for _, tc := range []struct {
		phase recovery.Phase
		want  string
	}{
		{recovery.Phase{State: recovery.CheckingPhase{}}, "recovering after the Rex restart (messages are held)"},
		{recovery.Phase{State: recovery.RestartingPhase{}, Try: 2}, "restarting (2/5) (messages are held)"},
		{recovery.Phase{State: recovery.NeedsPersonPhase{}, On: recovery.MissingConversation, Conversation: "old", Alternatives: []string{"available"}},
			"not recovered: conversation old is not in storage; found: available (messages are held)"},
		{recovery.Phase{State: recovery.NeedsPersonPhase{}, On: recovery.MissingConversation, Conversation: "old"},
			"not recovered: conversation old is not in storage (messages are held)"},
		{recovery.Phase{State: recovery.NeedsPersonPhase{}, On: recovery.NoConversation}, "not recovered: no conversation is recorded (messages are held)"},
		{recovery.Phase{State: recovery.NeedsPersonPhase{}, On: recovery.AttemptsExhausted, Try: 5, KnowsReportsMissed: true, ReportsMissed: 5}, "not recovered: no status after 5 restarts (messages are held)"},
		{recovery.Phase{State: recovery.NeedsPersonPhase{}, On: recovery.CannotTellIdle}, "not recovered: hergy cannot tell whether it is idle (messages are held)"},
		{recovery.Phase{State: recovery.NeedsPersonPhase{}, On: recovery.NoObservation}, "not recovered: hergy cannot read the pane (messages are held)"},
		{recovery.Phase{State: recovery.WaitingPhase{}, On: recovery.UnsentText}, "waiting to restart: unsent text in the prompt (messages are held)"},
		{recovery.Phase{State: recovery.WaitingPhase{}, On: recovery.BackgroundTask}, "waiting to restart: a background task is running (messages are held)"},
		{recovery.Phase{State: recovery.WaitingPhase{}, On: recovery.TurnRunning}, "waiting to restart: a turn is running (messages are held)"},
		{recovery.Phase{State: recovery.WaitingPhase{}, On: recovery.RecentInput}, "waiting to restart: the pane was used less than 2 minutes ago (messages are held)"},
		{recovery.Phase{State: recovery.SettledPhase{}}, ""},
		{recovery.Phase{State: recovery.EndedPhase{}}, ""},
	} {
		ref := staffing.AgentRef{Member: staffing.MemberRef{Launch: "launch", Name: "lead"}, ID: "agent"}
		phase := tc.phase
		phase.Agent = ref
		record := recovery.Record{Generation: ref.Member.Launch, Instance: "current", Members: map[string]recovery.Phase{"lead": phase}}
		holds := record.RecipientDisposition(record.Instance, ref, func() recovery.Presence { return recovery.Live })
		if got := RecoveryPhaseText(tc.phase, holds); got != tc.want {
			t.Errorf("%+v = %q, want %q", tc.phase, got, tc.want)
		}
		if got, want := RecoveryPhaseText(tc.phase, recovery.RecipientDisposition{}), strings.TrimSuffix(tc.want, " (messages are held)"); got != want {
			t.Errorf("%+v without a hold = %q, want %q", tc.phase, got, want)
		}
	}
}

func TestRecoveryExhaustedPreparationIsNotFiveRestarts(t *testing.T) {
	if err := i18n.Init(); err != nil {
		t.Fatal(err)
	}
	const want = "not recovered: recovery failed after 5 attempts"
	for _, known := range []bool{false, true} {
		phase := recovery.Phase{State: recovery.NeedsPersonPhase{}, On: recovery.AttemptsExhausted,
			Try: 5, KnowsReportsMissed: known}
		if got := RecoveryPhaseText(phase, recovery.RecipientDisposition{}); got != want {
			t.Fatalf("recovery message = %q, want %q", got, want)
		}
	}
}

func TestRecoveryPhaseTextLeavesUnclassifiedPhaseEmpty(t *testing.T) {
	if err := i18n.Init(); err != nil {
		t.Fatal(err)
	}
	if got := RecoveryPhaseText(recovery.Phase{}, recovery.RecipientDisposition{}); got != "" {
		t.Fatalf("unclassified recovery phase = %q, want no status or log message", got)
	}
}
