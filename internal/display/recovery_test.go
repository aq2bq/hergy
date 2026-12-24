package display

import (
	"testing"

	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/recovery"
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
		{recovery.Phase{Kind: recovery.Checking}, "recovering after the Rex restart (messages are held)"},
		{recovery.Phase{Kind: recovery.Restarting, Try: 2}, "restarting (2/5) (messages are held)"},
		{recovery.Phase{Kind: recovery.NeedsPerson, On: recovery.MissingConversation, Conversation: "old", Alternatives: []string{"available"}},
			"not recovered: conversation old is not in storage; found: available (messages are held)"},
		{recovery.Phase{Kind: recovery.NeedsPerson, On: recovery.MissingConversation, Conversation: "old"},
			"not recovered: conversation old is not in storage (messages are held)"},
		{recovery.Phase{Kind: recovery.NeedsPerson, On: recovery.NoConversation}, "not recovered: no conversation is recorded (messages are held)"},
		{recovery.Phase{Kind: recovery.NeedsPerson, On: recovery.AttemptsExhausted, Try: 5, KnowsReportsMissed: true, ReportsMissed: 5}, "not recovered: no status after 5 restarts (messages are held)"},
		{recovery.Phase{Kind: recovery.NeedsPerson, On: recovery.CannotTellIdle}, "not recovered: hergy cannot tell whether it is idle (messages are held)"},
		{recovery.Phase{Kind: recovery.NeedsPerson, On: recovery.NoObservation}, "not recovered: hergy cannot read the pane (messages are held)"},
		{recovery.Phase{Kind: recovery.Waiting, On: recovery.UnsentText}, "waiting to restart: unsent text in the prompt (messages are held)"},
		{recovery.Phase{Kind: recovery.Waiting, On: recovery.BackgroundTask}, "waiting to restart: a background task is running (messages are held)"},
		{recovery.Phase{Kind: recovery.Waiting, On: recovery.TurnRunning}, "waiting to restart: a turn is running (messages are held)"},
		{recovery.Phase{Kind: recovery.Waiting, On: recovery.RecentInput}, "waiting to restart: the pane was used less than 2 minutes ago (messages are held)"},
		{recovery.Phase{Kind: recovery.Settled}, ""},
		{recovery.Phase{Kind: recovery.Ended}, ""},
	} {
		if got := RecoveryPhaseText(tc.phase); got != tc.want {
			t.Errorf("%+v = %q, want %q", tc.phase, got, tc.want)
		}
	}
}

func TestRecoveryExhaustedPreparationIsNotFiveRestarts(t *testing.T) {
	if err := i18n.Init(); err != nil {
		t.Fatal(err)
	}
	const want = "not recovered: recovery failed after 5 attempts (messages are held)"
	for _, known := range []bool{false, true} {
		phase := recovery.Phase{Kind: recovery.NeedsPerson, On: recovery.AttemptsExhausted,
			Try: 5, KnowsReportsMissed: known}
		if got := RecoveryPhaseText(phase); got != want {
			t.Fatalf("recovery message = %q, want %q", got, want)
		}
	}
}

func TestRecoveryPhaseTextLeavesUnclassifiedPhaseEmpty(t *testing.T) {
	if err := i18n.Init(); err != nil {
		t.Fatal(err)
	}
	if got := RecoveryPhaseText(recovery.Phase{}); got != "" {
		t.Fatalf("unclassified recovery phase = %q, want no status or log message", got)
	}
}
