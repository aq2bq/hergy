package statefile

import (
	"fmt"
	"os"
	"testing"

	"github.com/aq2bq/hergy/internal/recovery"
)

func TestRecoveryPhaseAndReasonKeepTheirSavedValues(t *testing.T) {
	waiting := func(reason recovery.Reason) recovery.WaitingPhase {
		return recovery.WaitingPhase{LiveReading: recovery.LiveReading{Reason: recovery.WaitingReason(reason)}}
	}
	needsPerson := func(cause recovery.NeedsPersonCause) recovery.NeedsPersonPhase {
		return recovery.NeedsPersonPhase{Cause: cause}
	}
	for _, test := range []struct {
		state      recovery.PhaseState
		phase, why string
	}{
		{recovery.SettledPhase{}, "settled", ""},
		{recovery.EndedPhase{}, "ended", ""},
		{recovery.CheckingPhase{Unreadable: recovery.LiveReading{Reason: recovery.WaitingReason(recovery.NoObservation)}}, "checking", "no-observation"},
		{waiting(recovery.UnsentText), "waiting", "draft"},
		{waiting(recovery.BackgroundTask), "waiting", "background-task"},
		{waiting(recovery.TurnRunning), "waiting", "turn"},
		{waiting(recovery.Question), "waiting", "question"},
		{waiting(recovery.RecentInput), "waiting", "recent-input"},
		{waiting("future-reason"), "waiting", "future-reason"},
		{recovery.RestartingPhase{}, "restarting", ""},
		{needsPerson(recovery.ObservationUnavailable{Reading: recovery.LiveReading{Reason: recovery.WaitingReason(recovery.CannotTellIdle)}}), "needs-person", "unknown"},
		{needsPerson(recovery.ConversationUnavailable{Reason: recovery.NeedsPersonReason(recovery.MissingConversation)}), "needs-person", "missing-session"},
		{needsPerson(recovery.ConversationUnavailable{Reason: recovery.NeedsPersonReason(recovery.NoConversation)}), "needs-person", "no-session"},
		{needsPerson(recovery.AttemptsExhaustedCause{}), "needs-person", "attempts-exhausted"},
		{needsPerson(recovery.UnknownCause{Reason: "future-reason"}), "needs-person", "future-reason"},
		{recovery.UnknownPhase{Name: "future-phase", Reason: "future-reason"}, "future-phase", "future-reason"},
	} {
		t.Run(test.phase+"/"+test.why, func(t *testing.T) {
			want := recovery.Phase{State: test.state}
			path := Path(t.TempDir(), "demo")
			record := recovery.Record{Generation: "generation", Instance: "server",
				Members: map[string]recovery.Phase{"demo-lead": want}}
			if err := Save(path, record); err != nil {
				t.Fatal(err)
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			field := fmt.Sprintf(`"phase": %q`, test.phase)
			if test.why != "" {
				field += fmt.Sprintf(",\n      \"reason\": %q", test.why)
			}
			modelField := fmt.Sprintf(`"phase": %q`, test.phase)
			if test.why != "" {
				modelField += fmt.Sprintf(",\n        \"reason\": %q", test.why)
			}
			expected := fmt.Sprintf(`{
  "generation": "generation",
  "instance_id": "server",
  "members": {
    "demo-lead": {
      %s
    }
  },
  "recovery_model": {
    "version": 1,
    "launch": "generation",
    "server_instance": "server",
    "members": {
      "demo-lead": {
        %s
      }
    }
  }
}
`, field, modelField)
			if string(raw) != expected {
				t.Fatalf("saved recovery file = %s\nwant %s", raw, expected)
			}
			legacy := fmt.Sprintf(`{"members":{"demo-lead":{%s}}}`, field)
			for _, input := range []string{legacy, expected} {
				got, err := Read([]byte(input))
				phase := got.Members["demo-lead"]
				if err != nil || phase.Kind() != want.Kind() || phase.Reason() != want.Reason() {
					t.Fatalf("read Kind=%q, Reason=%q, %v; want Kind=%q, Reason=%q", phase.Kind(), phase.Reason(), err, want.Kind(), want.Reason())
				}
			}
		})
	}
}

func TestRecoveryOutcomeKeepsItsSavedValue(t *testing.T) {
	for _, tc := range []struct {
		name, wire string
		outcome    recovery.Outcome
	}{
		{"empty", "", ""},
		{"restored", "restored", recovery.Restored},
		{"recovered", "recovered", recovery.Recovered},
		{"unknown", "future-outcome", "future-outcome"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := Path(t.TempDir(), "demo")
			record := recovery.Record{Generation: "generation", Instance: "server",
				Members: map[string]recovery.Phase{"demo-lead": {State: recovery.SettledPhase{Outcome: tc.outcome}}}}
			if err := Save(path, record); err != nil {
				t.Fatal(err)
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var field string
			if tc.wire != "" {
				field = fmt.Sprintf(",\n        \"outcome\": %q", tc.wire)
			}
			want := fmt.Sprintf(`{
  "generation": "generation",
  "instance_id": "server",
  "members": {
    "demo-lead": {
      "phase": "settled"
    }
  },
  "recovery_model": {
    "version": 1,
    "launch": "generation",
    "server_instance": "server",
    "members": {
      "demo-lead": {
        "phase": "settled"%s
      }
    }
  }
}
`, field)
			if string(raw) != want {
				t.Fatalf("saved recovery file = %s\nwant %s", raw, want)
			}
			got, err := Read(raw)
			if p := got.Members["demo-lead"]; err != nil || p.State.(recovery.SettledPhase).Outcome != tc.outcome {
				t.Fatalf("read outcome = %q, %v; want %q", p.State.(recovery.SettledPhase).Outcome, err, tc.outcome)
			}
		})
	}
}
