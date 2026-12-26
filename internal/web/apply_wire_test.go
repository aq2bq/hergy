package web

import (
	"encoding/json"
	"testing"

	"github.com/aq2bq/hergy/internal/app"
)

func TestApplyChangeKindsKeepTheirWebJSON(t *testing.T) {
	changes := []app.Change{
		{Kind: "no_record", Text: "changed"},
		{Kind: "prompt", Text: "changed"},
		{Kind: "roster", Text: "changed"},
		{Kind: "template", Text: "changed"},
		{Kind: "turn", Text: "changed"},
		{Kind: "worker", Text: "changed"},
		{Kind: "worker_profile", Text: "changed"},
		{Kind: "document", Document: "rules.md", Text: "changed", Diff: "diff"},
		{Kind: "start", Text: "changed"},
		{Kind: "env", Text: "changed"},
	}
	list := ApplyDTO(app.ApplyList{Instances: []app.ApplyInstance{{Members: []app.ApplyMember{{Changes: changes}, {}}}}})
	data, err := json.Marshal(list.Instances[0].Members[0].Changes)
	if err != nil {
		t.Fatal(err)
	}
	want := `[{"kind":"no_record","text":"changed"},{"kind":"prompt","text":"changed"},{"kind":"roster","text":"changed"},{"kind":"template","text":"changed"},{"kind":"turn","text":"changed"},{"kind":"worker","text":"changed"},{"kind":"worker_profile","text":"changed"},{"kind":"document","document":"rules.md","text":"changed","diff":"diff"},{"kind":"start","text":"changed"},{"kind":"env","text":"changed"}]`
	if string(data) != want {
		t.Fatalf("changes = %s, want %s", data, want)
	}
	if empty := list.Instances[0].Members[1].Changes; empty == nil || len(empty) != 0 {
		t.Fatalf("empty changes = %#v, want an empty array", empty)
	}
}
