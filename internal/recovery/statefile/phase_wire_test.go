package statefile

import (
	"fmt"
	"os"
	"testing"

	"github.com/aq2bq/hergy/internal/recovery"
)

func TestRecoveryPhaseAndReasonKeepTheirSavedValues(t *testing.T) {
	for _, test := range []struct {
		state      recovery.PhaseState
		reason     recovery.Reason
		phase, why string
	}{
		{nil, recovery.NoClassifier, "", ""},
		{recovery.SettledPhase{}, recovery.NoClassifier, "settled", ""},
		{recovery.EndedPhase{}, recovery.NoClassifier, "ended", ""},
		{recovery.CheckingPhase{}, recovery.Resting, "checking", "resting"},
		{recovery.WaitingPhase{}, recovery.UnsentText, "waiting", "draft"},
		{recovery.WaitingPhase{}, recovery.BackgroundTask, "waiting", "background-task"},
		{recovery.WaitingPhase{}, recovery.TurnRunning, "waiting", "turn"},
		{recovery.WaitingPhase{}, recovery.Question, "waiting", "question"},
		{recovery.WaitingPhase{}, recovery.RecentInput, "waiting", "recent-input"},
		{recovery.RestartingPhase{}, recovery.NoObservation, "restarting", "no-observation"},
		{recovery.NeedsPersonPhase{}, recovery.CannotTellIdle, "needs-person", "unknown"},
		{recovery.NeedsPersonPhase{}, recovery.MissingConversation, "needs-person", "missing-session"},
		{recovery.NeedsPersonPhase{}, recovery.NoConversation, "needs-person", "no-session"},
		{recovery.NeedsPersonPhase{}, recovery.AttemptsExhausted, "needs-person", "attempts-exhausted"},
		{recovery.UnknownPhase{Name: "future-phase"}, "future-reason", "future-phase", "future-reason"},
	} {
		t.Run(test.phase+"/"+test.why, func(t *testing.T) {
			want := recovery.Phase{State: test.state, On: test.reason}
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
				if err != nil || projectPhase(phase).Kind != projectPhase(want).Kind || phase.On != want.On {
					t.Fatalf("read Kind=%q, Reason=%q, %v; want Kind=%q, Reason=%q", projectPhase(phase).Kind, phase.On, err, projectPhase(want).Kind, want.On)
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
			if p := got.Members["demo-lead"]; err != nil || readOutcome(projectModelPhase(p, projectPhase(p)).Outcome) != tc.outcome {
				t.Fatalf("read outcome = %q, %v; want %q", readOutcome(projectModelPhase(p, projectPhase(p)).Outcome), err, tc.outcome)
			}
		})
	}
}
