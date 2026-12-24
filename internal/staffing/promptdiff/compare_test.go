package promptdiff

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/settings/migrate"
	"github.com/aq2bq/hergy/internal/settings/prompttext"

	"github.com/aq2bq/hergy/internal/settings"

	"github.com/aq2bq/hergy/internal/staffing"

	"github.com/aq2bq/hergy/internal/i18n"
)

func TestMain(m *testing.M) {
	if err := i18n.Init(); err != nil {
		panic(err)
	}
	if err := i18n.Use("ja"); err != nil {
		panic(err)
	}
	os.Exit(m.Run())
}

func TestCompareReadsRulesTurnsAndWorkers(t *testing.T) {
	oldDoc := "- 古い本文。\n"
	nowDoc := "- 新しい本文。\n- 足した本文。\n"
	oldPrompt := "## Team agreements\n\n" + oldDoc + "\n## ターンを渡す相手\nあなたがターンを渡す相手:\n- demo-reviewer（ロール reviewer）\n"
	current := staffing.MemberStart{
		Name: fixtureMemberTarget("demo", "lead"), Short: fixtureShortName("lead"), Role: "lead", Prompt: "new prompt",
		Segments: []prompttext.Segment{
			{Kind: "team_rules", Text: "\n" + nowDoc, Origin: prompttext.Origin{Path: "demo/agreement.md"}},
			{Kind: "turns", Text: "\n## ターンを渡す相手\nあなたがターンを渡す相手:\n- demo-builder（ロール builder）\n"},
			{Kind: "workers", Text: "\n## ワーカーの追加\n必要なときは、次の「目的 → プロファイル」の組でワーカーを追加してよい: 校正 → cheap\n"},
		},
		Turns:   []string{"demo-builder"},
		Workers: []settings.WorkerSlot{{From: "lead", Purpose: testPurpose("校正"), Profile: "cheap"}},
	}
	changes := compareFixture(oldPrompt, map[string]string{
		".hergy/teams/demo/agreement.md": oldDoc,
	}, current, []Doc{{
		Path: ".hergy/teams/demo/agreement.md", Display: "demo/agreement.md", Text: nowDoc,
	}})
	for _, want := range []struct {
		kind         staffing.ChangeKind
		turn, worker string
	}{
		{kind: staffing.DocumentChanged},
		{kind: staffing.TurnChanged, turn: "lead → builder"},
		{kind: staffing.WorkerChanged, worker: "校正"},
	} {
		if !slices.ContainsFunc(changes, func(change Change) bool {
			return change.Kind == want.kind && change.Turn == want.turn && change.Worker == want.worker
		}) {
			t.Errorf("changes = %+v, want %+v", changes, want)
		}
	}
	for _, change := range changes {
		if change.Text == "" {
			t.Errorf("change %+v has no sentence", change)
		}
	}
}

func TestCompareIsEmptyForTheSamePrompt(t *testing.T) {
	current := staffing.MemberStart{Prompt: "same"}
	if changes := compareFixture("same", nil, current, nil); len(changes) != 0 {
		t.Errorf("changes = %+v, want none", changes)
	}
	if changes := compareFixture("", nil, current, nil); len(changes) != 1 || changes[0].Kind != staffing.NoPromptReceipt {
		t.Errorf("no record = %+v, want the no_record change", changes)
	}
}

// TestPreambleSaysWhatChangedAndWhatToDo: a send with changes is headed with the
// reason, each change, and the words that make the text the new bootstrap prompt
// without restarting the work. A send with no change gets no preamble.
func TestPreambleSaysWhatChangedAndWhatToDo(t *testing.T) {
	if got := Preamble(nil); got != "" {
		t.Errorf("a send with no change is headed with %q, want nothing", got)
	}
	got := Preamble([]Change{{Kind: staffing.DocumentChanged, Handed: "L1 を直した"}, {Kind: staffing.RosterChanged, Handed: "名簿が変わった"}})
	for _, want := range []string{
		string(i18n.Handed("apply.preamble_lead")),
		"- L1 を直した",
		"- 名簿が変わった",
		string(i18n.Handed("apply.preamble_close")),
	} {
		if !strings.Contains(string(got), want) {
			t.Errorf("preamble = %q, want %q", got, want)
		}
	}
}

// TestCompareReadsOnlyTheTurnItemsOfTheOldNote: a team that writes its own
// prompt can put its roster right after the turns note, with no heading between.
// A roster line ("- lead: demo-lead") is not a turn, so changing one turn names
// the one turn added and the one taken away, and invents none (r-7aad).
func TestCompareReadsOnlyTheTurnItemsOfTheOldNote(t *testing.T) {
	oldPrompt := "\n## ターンを渡す相手\nあなたがターンを渡す相手:\n- demo-lead（ロール lead）\n" +
		"- 人間（ターンを渡したら、止まって人の答えを待つ）\n" +
		"- lead: demo-lead\n- builder: demo-builder（あなた）\n"
	current := staffing.MemberStart{
		Name: fixtureMemberTarget("demo", "builder"), Short: fixtureShortName("builder"), Prompt: "new prompt",
		Segments: []prompttext.Segment{{
			Kind: "turns",
			Text: "\n## ターンを渡す相手\nあなたがターンを渡す相手:\n- demo-checker（ロール builder）\n" +
				"- 人間（ターンを渡したら、止まって人の答えを待つ）\n",
		}},
		Turns: []string{"demo-checker", "human"},
	}
	changes := compareFixture(oldPrompt, nil, current, nil)
	var turns []string
	for _, change := range changes {
		if change.Kind == staffing.TurnChanged {
			turns = append(turns, change.Turn)
		}
	}
	want := []string{"builder → checker", "builder → lead"}
	if !slices.Equal(turns, want) {
		t.Errorf("turns = %v, want %v (changes %+v)", turns, want, changes)
	}
}

// TestAChangedWorkerProfileIsNotAnAddedWorker: a purpose that already stood in
// the old note with another profile is a profile change, so a person is told
// that, not that the worker was added (d-36ef).
func TestAChangedWorkerProfileIsNotAnAddedWorker(t *testing.T) {
	segment := "\n## ワーカーの追加\n必要なときは、次の「目的 → プロファイル」の組でワーカーを追加してよい: 校正 → cheap\n"
	old := "## ワーカーの追加\n必要なときは、次の「目的 → プロファイル」の組でワーカーを追加してよい: 校正 → cheap\n"
	current := staffing.MemberStart{Workers: []settings.WorkerSlot{{Purpose: testPurpose("校正"), Profile: "good"}}}
	changes := workerChanges(current, segment, old)
	if len(changes) != 1 || changes[0].Kind != staffing.WorkerProfileChanged {
		t.Fatalf("changes = %+v, want one worker_profile change", changes)
	}
	if !strings.Contains(changes[0].Text, "校正") {
		t.Errorf("the text = %q, want the purpose named", changes[0].Text)
	}
}

func TestProseChangesIncludeEmptyDeletedAndLegacyDocuments(t *testing.T) {
	const path = "/roles/builder.md"
	legacy := "version: 1\nsections:\n  - rules:\n      - id: ABCD\n        text: Before.\n"
	cases := []struct {
		name          string
		old           map[string]string
		docs          []Doc
		diff, message string
	}{
		{"empty", map[string]string{path: "Before.\n"}, []Doc{{Path: path, Display: path}}, "- Before.", ""},
		{"deleted", map[string]string{path: "Before.\n"}, nil, "- Before.", ""},
		{"legacy", map[string]string{"/roles/builder.yaml": legacy}, []Doc{{Path: path, Display: path, Text: "After.\n"}}, "- - Before.", ""},
		{"unreadable", map[string]string{"/roles/builder.yaml": "["}, []Doc{{Path: path, Display: path, Text: "After.\n"}}, "", i18n.Tf("delivery.document_unreadable", "builder.md")},
		{"unreadable removed", map[string]string{"/roles/builder.yaml": "["}, nil, "", i18n.Tf("delivery.document_unreadable", "builder.md")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			received := receiptFixture("previous prompt", tc.old)
			before := slices.Clone(received.Docs)
			got := Compare(fixtureDemoTeam(), received, staffing.MemberStart{Prompt: "next prompt"}, tc.docs, readLegacyRuleFixture)
			if len(got) != 1 || got[0].Kind != staffing.DocumentChanged {
				t.Fatalf("changes: %+v", got)
			}
			if tc.diff != "" && !strings.Contains(got[0].Diff, tc.diff) {
				t.Fatalf("diff: %+v", got)
			}
			if tc.message != "" && got[0].Text != tc.message {
				t.Fatalf("message: %+v", got)
			}
			if !slices.Equal(received.Docs, before) {
				t.Fatal("receipt documents rewritten")
			}
		})
	}
}

func compareFixture(oldPrompt string, oldDocs map[string]string, current staffing.MemberStart, docs []Doc) []Change {
	return Compare(fixtureDemoTeam(), receiptFixture(oldPrompt, oldDocs), current, docs, readLegacyRuleFixture)
}

func receiptFixture(oldPrompt string, oldDocs map[string]string) staffing.Receipt {
	received := staffing.Receipt{Lang: "ja", Prompt: oldPrompt}
	for path, text := range oldDocs {
		received.Docs = append(received.Docs, staffing.RuleText{Path: path, Text: text})
	}
	return received
}

func readLegacyRuleFixture(text, path string) (string, error) {
	document, err := migrate.Convert(text, path)
	return document.Text, err
}
