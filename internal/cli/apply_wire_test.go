package cli

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/aq2bq/hergy/internal/app"
	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/staffing"
)

func TestApplyChangeKindsKeepTheirCLIJSON(t *testing.T) {
	var out bytes.Buffer
	team := app.RunningInstance{Name: name.Observe("demo")}
	members := []plannedMember{
		{Instance: team, Changes: []app.Change{{Kind: staffing.DocumentChanged, Document: "rules.md", Text: "changed", Diff: "diff"}}},
		{Instance: team},
	}
	if err := printApplyPlan(&out, deliveryPlan{}, members, nil, true); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Instances []struct {
			Members []struct {
				Changes json.RawMessage `json:"Changes"`
			} `json:"Members"`
		} `json:"teams"`
	}
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{`[{"kind":"document","document":"rules.md","text":"changed","diff":"diff"}]`, "null"} {
		if value := string(got.Instances[0].Members[i].Changes); value != want {
			t.Errorf("changes[%d] = %s, want %s", i, value, want)
		}
	}
}
