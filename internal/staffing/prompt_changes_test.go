package staffing

import (
	"slices"
	"strings"
	"testing"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/settings/migrate"
	"github.com/aq2bq/hergy/internal/settings/prompttext"

	"github.com/aq2bq/hergy/internal/settings"

	"github.com/aq2bq/hergy/internal/i18n"
)

func TestCompareReadsRulesTurnsAndWorkers(t *testing.T) {
	useDeliveryJapanese(t)
	oldDoc := "- 古い本文。\n"
	nowDoc := "- 新しい本文。\n- 足した本文。\n"
	oldPrompt := "## Team agreements\n\n" + oldDoc + "\n## ターンを渡す相手\nあなたがターンを渡す相手:\n- demo-reviewer（ロール reviewer）\n"
	current := MemberStart{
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
	}, current, []PromptDocument{{
		Path: ".hergy/teams/demo/agreement.md", Display: "demo/agreement.md", Text: nowDoc,
	}})
	for _, want := range []struct {
		kind         ChangeKind
		turn, worker string
	}{
		{kind: DocumentChanged},
		{kind: TurnChanged, turn: "lead → builder"},
		{kind: WorkerChanged, worker: "校正"},
	} {
		if !slices.ContainsFunc(changes, func(change DeliveryChange) bool {
			return change.Kind == want.kind && change.Turn == want.turn && change.Worker == want.worker
		}) {
			t.Errorf("changes = %+v, want %+v", changes, want)
		}
	}
	for _, change := range changes {
		if deliverySentence(change) == "" {
			t.Errorf("change %+v has no sentence", change)
		}
	}
}

func TestCompareIsEmptyForTheSamePrompt(t *testing.T) {
	useDeliveryJapanese(t)
	current := MemberStart{Prompt: "same"}
	if changes := compareFixture("same", nil, current, nil); len(changes) != 0 {
		t.Errorf("changes = %+v, want none", changes)
	}
	if changes := compareFixture("", nil, current, nil); len(changes) != 1 || changes[0].Kind != NoPromptReceipt {
		t.Errorf("no record = %+v, want the no_record change", changes)
	}
}

// TestCompareReadsOnlyTheTurnItemsOfTheOldNote: a team that writes its own
// prompt can put its roster right after the turns note, with no heading between.
// A roster line ("- lead: demo-lead") is not a turn, so changing one turn names
// the one turn added and the one taken away, and invents none (r-7aad).
func TestCompareReadsOnlyTheTurnItemsOfTheOldNote(t *testing.T) {
	useDeliveryJapanese(t)
	oldPrompt := "\n## ターンを渡す相手\nあなたがターンを渡す相手:\n- demo-lead（ロール lead）\n" +
		"- 人間（ターンを渡したら、止まって人の答えを待つ）\n" +
		"- lead: demo-lead\n- builder: demo-builder（あなた）\n"
	current := MemberStart{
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
		if change.Kind == TurnChanged {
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
	useDeliveryJapanese(t)
	segment := "\n## ワーカーの追加\n必要なときは、次の「目的 → プロファイル」の組でワーカーを追加してよい: 校正 → cheap\n"
	old := "## ワーカーの追加\n必要なときは、次の「目的 → プロファイル」の組でワーカーを追加してよい: 校正 → cheap\n"
	current := MemberStart{Workers: []settings.WorkerSlot{{Purpose: testPurpose("校正"), Profile: "good"}}}
	current.Prompt = "new prompt"
	current.Segments = []prompttext.Segment{{Kind: "workers", Text: segment}}
	changes := compareFixture(old, nil, current, nil)
	if len(changes) != 1 || changes[0].Kind != WorkerProfileChanged {
		t.Fatalf("changes = %+v, want one worker_profile change", changes)
	}
	if !strings.Contains(deliverySentence(changes[0]), "校正") {
		t.Errorf("the text = %q, want the purpose named", deliverySentence(changes[0]))
	}
}

func TestProseChangesIncludeEmptyDeletedAndLegacyDocuments(t *testing.T) {
	useDeliveryJapanese(t)
	const path = "/roles/builder.md"
	legacy := "version: 1\nsections:\n  - rules:\n      - id: ABCD\n        text: Before.\n"
	cases := []struct {
		name          string
		old           map[string]string
		docs          []PromptDocument
		diff, message string
	}{
		{"empty", map[string]string{path: "Before.\n"}, []PromptDocument{{Path: path, Display: path}}, "- Before.", ""},
		{"deleted", map[string]string{path: "Before.\n"}, nil, "- Before.", ""},
		{"legacy", map[string]string{"/roles/builder.yaml": legacy}, []PromptDocument{{Path: path, Display: path, Text: "After.\n"}}, "- - Before.", ""},
		{"unreadable", map[string]string{"/roles/builder.yaml": "["}, []PromptDocument{{Path: path, Display: path, Text: "After.\n"}}, "", i18n.Tf("delivery.document_unreadable", "builder.md")},
		{"unreadable removed", map[string]string{"/roles/builder.yaml": "["}, nil, "", i18n.Tf("delivery.document_unreadable", "builder.md")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			received := receiptFixture("previous prompt", tc.old)
			before := slices.Clone(received.Docs)
			got := compareDeliveredFixture(received, MemberStart{Prompt: "next prompt"}, tc.docs)
			if len(got) != 1 || got[0].Kind != DocumentChanged {
				t.Fatalf("changes: %+v", got)
			}
			if tc.diff != "" && !strings.Contains(got[0].Diff, tc.diff) {
				t.Fatalf("diff: %+v", got)
			}
			if tc.message != "" && deliverySentence(got[0]) != tc.message {
				t.Fatalf("message: %+v", got)
			}
			if !slices.Equal(received.Docs, before) {
				t.Fatal("receipt documents rewritten")
			}
		})
	}
}

func compareFixture(oldPrompt string, oldDocs map[string]string, current MemberStart, docs []PromptDocument) []DeliveryChange {
	return compareDeliveredFixture(receiptFixture(oldPrompt, oldDocs), current, docs)
}

func receiptFixture(oldPrompt string, oldDocs map[string]string) Receipt {
	received := Receipt{Lang: "ja", Prompt: oldPrompt}
	for path, text := range oldDocs {
		received.Docs = append(received.Docs, RuleText{Path: path, Text: text})
	}
	return received
}

func readLegacyRuleFixture(text, path string) (string, error) {
	document, err := migrate.Convert(text, path)
	return document.Text, err
}

func compareDeliveredFixture(received Receipt, current MemberStart, docs []PromptDocument) []DeliveryChange {
	received.Name = current.Name.String()
	launch := Restore(Registration{Team: fixtureDemoTeam().String(), Received: []Receipt{received}})
	return launch.CompareReceivedPrompt(current, docs, readLegacyRuleFixture)
}

func useDeliveryJapanese(t *testing.T) {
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

func deliverySentence(change DeliveryChange) string {
	key, args := change.Message()
	if len(args) == 0 {
		return i18n.T(key)
	}
	return i18n.Tf(key, args...)
}

func testPurpose(s string) domainname.Purpose {
	n, err := domainname.ParsePurpose(s)
	if err != nil {
		panic(err)
	}
	return n
}

func fixtureMemberTarget(team, short string) domainname.AgentName {
	t, e := domainname.ParseTeamName(team)
	if e != nil {
		panic(e)
	}
	m, e := domainname.ParseMemberName(short)
	if e != nil {
		panic(e)
	}
	n, e := t.Member(m)
	if e != nil {
		panic(e)
	}
	return n
}
func fixtureShortName(s string) domainname.ShortName {
	if s == "" {
		return domainname.ShortName{}
	}
	n, e := domainname.ParseMemberName(s)
	if e != nil {
		panic(e)
	}
	return n.Short()
}

func fixtureDemoTeam() domainname.TeamName {
	n, e := domainname.ParseTeamName("demo")
	if e != nil {
		panic(e)
	}
	return n
}
