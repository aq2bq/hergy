package statefile

import (
	"encoding/json"
	"os"
	"testing"
)

func TestUnknownRecoveryPhaseSurvivesReadAndSave(t *testing.T) {
	const members = `"members":{"lead":{"phase":"future-phase","reason":"future-reason"}}`
	for _, tc := range []struct {
		name, raw string
	}{
		{"legacy", `{"generation":"g","instance_id":"server",` + members + `}`},
		{"model", `{"recovery_model":{"version":1,"launch":"g","server_instance":"server",` + members + `}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			record, err := Read([]byte(tc.raw))
			if err != nil {
				t.Fatal(err)
			}
			path := Path(t.TempDir(), "demo")
			if err := Save(path, record); err != nil {
				t.Fatal(err)
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			type row struct {
				Phase  string `json:"phase"`
				Reason string `json:"reason"`
			}
			var saved struct {
				Members map[string]row `json:"members"`
				Model   struct {
					Members map[string]row `json:"members"`
				} `json:"recovery_model"`
			}
			if err := json.Unmarshal(raw, &saved); err != nil {
				t.Fatal(err)
			}
			want := row{Phase: "future-phase", Reason: "future-reason"}
			if legacy, model := saved.Members["lead"], saved.Model.Members["lead"]; legacy != want || model != want {
				t.Fatalf("legacy and model rows = %+v, %+v; want %+v in both", legacy, model, want)
			}
		})
	}
}
