package statefile

import (
	"fmt"
	"os"
	"testing"

	"github.com/aq2bq/hergy/internal/recovery"
)

func TestRecoveryPhaseAndReasonKeepTheirSavedValues(t *testing.T) {
	for _, test := range []struct {
		kind       recovery.Kind
		reason     recovery.Reason
		phase, why string
	}{
		{"", recovery.NoClassifier, "", ""},
		{recovery.Settled, recovery.NoClassifier, "settled", ""},
		{recovery.Ended, recovery.NoClassifier, "ended", ""},
		{recovery.Checking, recovery.Resting, "checking", "resting"},
		{recovery.Waiting, recovery.UnsentText, "waiting", "draft"},
		{recovery.Waiting, recovery.BackgroundTask, "waiting", "background-task"},
		{recovery.Waiting, recovery.TurnRunning, "waiting", "turn"},
		{recovery.Waiting, recovery.Question, "waiting", "question"},
		{recovery.Waiting, recovery.RecentInput, "waiting", "recent-input"},
		{recovery.Restarting, recovery.NoObservation, "restarting", "no-observation"},
		{recovery.NeedsPerson, recovery.CannotTellIdle, "needs-person", "unknown"},
		{recovery.NeedsPerson, recovery.MissingConversation, "needs-person", "missing-session"},
		{recovery.NeedsPerson, recovery.NoConversation, "needs-person", "no-session"},
		{recovery.NeedsPerson, recovery.AttemptsExhausted, "needs-person", "attempts-exhausted"},
		{"future-phase", "future-reason", "future-phase", "future-reason"},
	} {
		t.Run(test.phase+"/"+test.why, func(t *testing.T) {
			want := recovery.Phase{Kind: test.kind, On: test.reason}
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
				if err != nil || phase.Kind != want.Kind || phase.On != want.On {
					t.Fatalf("read Kind=%q, Reason=%q, %v; want Kind=%q, Reason=%q", phase.Kind, phase.On, err, want.Kind, want.On)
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
				Members: map[string]recovery.Phase{"demo-lead": {Kind: recovery.Settled, Outcome: tc.outcome}}}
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
			if p := got.Members["demo-lead"]; err != nil || p.Outcome != tc.outcome {
				t.Fatalf("read outcome = %q, %v; want %q", p.Outcome, err, tc.outcome)
			}
		})
	}
}
