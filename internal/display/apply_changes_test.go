package display

import (
	"encoding/json"
	"testing"

	"github.com/aq2bq/hergy/internal/i18n"

	"github.com/aq2bq/hergy/internal/staffing"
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
		source := DeliveryChange{Kind: kind, Document: "guide.md", Turn: "lead", Worker: "review",
			Text: "changed", Diff: "delta", Handed: "agent text"}
		got, err := json.Marshal(ApplyChanges([]DeliveryChange{source}))
		want := `[{"kind":"` + code + `","document":"guide.md","turn":"lead","worker":"review","text":"changed","diff":"delta"}]`
		if err != nil || string(got) != want {
			t.Errorf("Apply change %s = %s, %v, want %s", code, got, err, want)
		}
	}
	if ApplyChanges(nil) != nil || ApplyChanges([]DeliveryChange{}) == nil {
		t.Error("Apply changes must preserve the distinction between a nil and an empty slice")
	}
}

func TestDeliveryMessagesCoverEveryChangeDetail(t *testing.T) {
	useApplyJapanese(t)
	want := map[staffing.ChangeDetail]struct {
		key string
		arg string
	}{
		staffing.MissingPrompt:          {"delivery.no_record", ""},
		staffing.PromptTextChanged:      {"delivery.prompt_changed", ""},
		staffing.PromptRosterChanged:    {"delivery.roster_changed", ""},
		staffing.PromptTemplateChanged:  {"delivery.template_changed", ""},
		staffing.TurnAdded:              {"delivery.turn_added", "lead → builder"},
		staffing.TurnRemoved:            {"delivery.turn_removed", "lead → builder"},
		staffing.WorkerProfileReplaced:  {"delivery.worker_profile_changed", "review"},
		staffing.WorkerAdded:            {"delivery.worker_added", "review"},
		staffing.WorkerRemoved:          {"delivery.worker_removed", "review"},
		staffing.RuleTextChanged:        {"delivery.document_changed", "guide.md"},
		staffing.RuleTextUnreadable:     {"delivery.document_unreadable", "guide.md"},
		staffing.StartCommandChanged:    {"apply.start_changed", ""},
		staffing.PaneEnvironmentChanged: {"apply.env_changed", ""},
	}
	for detail := staffing.NoChangeDetail + 1; detail < staffing.ChangeDetailCount; detail++ {
		change := staffing.DeliveryChange{
			Detail: detail, Turn: "lead → builder", Worker: "review", DocumentName: "guide.md",
		}
		expected, ok := want[detail]
		if !ok {
			t.Errorf("missing expected message for detail %d", detail)
			continue
		}
		text, handed := i18n.T(expected.key), i18n.Handed(expected.key)
		if expected.arg != "" {
			text, handed = i18n.Tf(expected.key, expected.arg), i18n.Handedf(expected.key, expected.arg)
		}
		got := RenderDeliveryChanges([]staffing.DeliveryChange{change}, true)[0]
		if got.Text != text || got.Handed != handed {
			t.Errorf("detail %d: got %q / %q, want %q / %q", detail, got.Text, got.Handed, text, handed)
		}
	}
}

func useApplyJapanese(t *testing.T) {
	t.Helper()
	if err := i18n.Init(); err != nil {
		t.Fatal(err)
	}
	language := i18n.HandedLanguage()
	t.Cleanup(func() { _ = i18n.Use(language) })
	if err := i18n.Use("ja"); err != nil {
		t.Fatal(err)
	}
}
