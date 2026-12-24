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
		{recovery.Waiting, recovery.Draft, "waiting", "draft"},
		{recovery.Waiting, recovery.Background, "waiting", "background-task"},
		{recovery.Waiting, recovery.Turn, "waiting", "turn"},
		{recovery.Waiting, recovery.Question, "waiting", "question"},
		{recovery.Waiting, recovery.RecentInput, "waiting", "recent-input"},
		{recovery.Restarting, recovery.NoObservation, "restarting", "no-observation"},
		{recovery.NeedsPerson, recovery.Unknown, "needs-person", "unknown"},
		{recovery.NeedsPerson, recovery.MissingSession, "needs-person", "missing-session"},
		{recovery.NeedsPerson, recovery.NoSession, "needs-person", "no-session"},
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
