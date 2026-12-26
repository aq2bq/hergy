package display

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/i18n"

	"github.com/aq2bq/hergy/internal/staffing"
)

var deliveryCases = []struct {
	change staffing.DeliveryChange
	code   string
	key    string
	arg    string
}{
	{nil, "", "", ""},
	{staffing.MissingPrompt{}, "no_record", "delivery.no_record", ""},
	{staffing.PromptTextChanged{}, "prompt", "delivery.prompt_changed", ""},
	{staffing.PromptRosterChanged{}, "roster", "delivery.roster_changed", ""},
	{staffing.PromptTemplateChanged{}, "template", "delivery.template_changed", ""},
	{staffing.TurnAdded{Turn: "lead → builder"}, "turn", "delivery.turn_added", "lead → builder"},
	{staffing.TurnRemoved{Turn: "lead → builder"}, "turn", "delivery.turn_removed", "lead → builder"},
	{staffing.WorkerProfileReplaced{Worker: "review"}, "worker_profile", "delivery.worker_profile_changed", "review"},
	{staffing.WorkerAdded{Worker: "review"}, "worker", "delivery.worker_added", "review"},
	{staffing.WorkerRemoved{Worker: "review"}, "worker", "delivery.worker_removed", "review"},
	{staffing.RuleTextChanged{DocumentName: "guide.md"}, "document", "delivery.document_changed", "guide.md"},
	{staffing.RuleTextUnreadable{DocumentName: "guide.md"}, "document", "delivery.document_unreadable", "guide.md"},
	{staffing.StartCommandChanged{}, "start", "apply.start_changed", ""},
	{staffing.PaneEnvironmentChanged{}, "env", "apply.env_changed", ""},
}

func TestApplyChangesKeepExistingCodesAndFields(t *testing.T) {
	for kind, tc := range deliveryCases {
		code := tc.code
		if tc.change != nil && code == "" {
			t.Errorf("no wire expectation for Apply change %d", kind)
			continue
		}
		projected, _, _ := deliveryMessage(tc.change)
		source := DeliveryChange{Kind: projected.Kind, Document: "guide.md", Turn: "lead", Worker: "review",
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
	checkDeliveryChangeFixtures(t)
	for detail, expected := range deliveryCases {
		change := expected.change
		if change == nil {
			continue
		}
		if expected.key == "" {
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

func checkDeliveryChangeFixtures(t *testing.T) {
	t.Helper()
	fixtures := make(map[string]bool)
	for _, tc := range deliveryCases {
		if typ := reflect.TypeOf(tc.change); typ != nil {
			if !typ.Comparable() {
				t.Errorf("%s cannot be compared by dedupe", typ)
			}
			fixtures[typ.Name()] = true
		}
	}

	// Read each marker declaration independently of the fixtures. A new
	// variant needs a fixture even after the production switch handles it.
	files, err := filepath.Glob("../staffing/*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		for _, declaration := range f.Decls {
			method, ok := declaration.(*ast.FuncDecl)
			if !ok || method.Recv == nil || method.Name.Name != "deliveryChange" {
				continue
			}
			receiver, ok := method.Recv.List[0].Type.(*ast.Ident)
			if !ok {
				t.Fatalf("%s: delivery changes must use named value types", fset.Position(method.Pos()))
			}
			if !fixtures[receiver.Name] {
				t.Errorf("missing delivery change fixture for %s", receiver.Name)
			}
			delete(fixtures, receiver.Name)
		}
	}
	for name := range fixtures {
		t.Errorf("delivery change fixture for %s has no marker declaration", name)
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
