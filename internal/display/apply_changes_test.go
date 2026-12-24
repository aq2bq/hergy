package display

import (
	"encoding/json"
	"testing"

	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/staffing/promptdiff"
)

func TestApplyChangesKeepExistingCodesAndFields(t *testing.T) {
	wantCodes := map[staffing.ChangeKind]string{
		staffing.NoChange:             "",
		staffing.NoPromptReceipt:      "no_record",
		staffing.PromptChanged:        "prompt",
		staffing.RosterChanged:        "roster",
		staffing.TemplateChanged:      "template",
		staffing.TurnChanged:          "turn",
		staffing.WorkerChanged:        "worker",
		staffing.WorkerProfileChanged: "worker_profile",
		staffing.DocumentChanged:      "document",
		staffing.StartChanged:         "start",
		staffing.EnvironmentChanged:   "env",
	}
	for kind := range staffing.ChangeKindCount {
		code, ok := wantCodes[kind]
		if !ok {
			t.Errorf("no wire expectation for Apply change %d", kind)
			continue
		}
		source := promptdiff.Change{Kind: kind, Document: "guide.md", Turn: "lead", Worker: "review",
			Text: "changed", Diff: "delta", Handed: "agent text"}
		got, err := json.Marshal(ApplyChanges([]promptdiff.Change{source}))
		want := `[{"kind":"` + code + `","document":"guide.md","turn":"lead","worker":"review","text":"changed","diff":"delta"}]`
		if err != nil || string(got) != want {
			t.Errorf("Apply change %s = %s, %v, want %s", code, got, err, want)
		}
	}
	if ApplyChanges(nil) != nil || ApplyChanges([]promptdiff.Change{}) == nil {
		t.Error("Apply changes must preserve the distinction between a nil and an empty slice")
	}
}
