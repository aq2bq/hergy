package web

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/aq2bq/hergy/internal/display"
	"github.com/aq2bq/hergy/internal/settings/profilecheck"
)

func TestSettingsProjectionUsesTheTemplateScopeForProfileChoices(t *testing.T) {
	project := p2File{entries: []profilecheck.Entry{{Name: "shared", Kind: "local"}, {Name: "local-only", Kind: "local"}}}
	global := p2File{entries: []profilecheck.Entry{{Name: "global-only", Kind: "global"}, {Name: "shared", Kind: "global"}}}
	local, localKinds := p2Resolved(p2Template{local: true}, project, global)
	if want := []p2Option{{Name: "shared", Kind: "local"}, {Name: "local-only", Kind: "local"}, {Name: "global-only", Kind: "global"}}; !slices.Equal(local, want) || localKinds["shared"] != "local" {
		t.Fatalf("local definition's options = %+v, kinds = %+v", local, localKinds)
	}
	shared, globalKinds := p2Resolved(p2Template{}, project, global)
	if want := []p2Option{{Name: "global-only", Kind: "global"}, {Name: "shared", Kind: "global"}}; !slices.Equal(shared, want) || globalKinds["shared"] != "global" {
		t.Fatalf("global definition's options = %+v, kinds = %+v", shared, globalKinds)
	}
	if row := p2RowOf("shared", project, global, nil, false); row.Kind != "local" || len(row.Places) != 2 || row.Places[1].State != "shadow" {
		t.Fatalf("shadowed profile row = %+v", row)
	}
}

func TestSettingsProjectionReportsWhereAProfileIsEffective(t *testing.T) {
	f := newFixture(t)
	s := f.server(t)
	f.write(t, "profiles.yaml", "version: 1\nprofiles:\n  shadowed:\n    kind: codex\n  local-only:\n    kind: codex\n")
	if err := os.MkdirAll(f.global, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.global, "profiles.yaml"), []byte("version: 1\nprofiles:\n  shadowed:\n    kind: claude\n  global-only:\n    kind: claude\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, asked, want string
		hidden            []string
	}{
		{name: "shadowed", asked: "global", want: "project", hidden: []string{"global"}},
		{name: "local-only", asked: "project", want: "project"},
		{name: "global-only", asked: "global", want: "global"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			answer, failure := (apiProfile{s}).Get(tc.name, tc.asked)
			if failure != nil {
				t.Fatalf("get: %+v", failure)
			}
			got := answer.(apiProfileGet)
			if got.Effective != tc.want || !slices.Equal(got.Hidden, tc.hidden) {
				t.Fatalf("effective = %s, hidden = %v", got.Effective, got.Hidden)
			}
		})
	}
}

func TestEditorChoicesReturnResolvedRoleAndProfileOrder(t *testing.T) {
	fixture := newCopyFixture(t)
	server := fixture.twoProjects(t)
	for _, tc := range []struct {
		kind, name string
	}{
		{apiRoleKind, "lead"},
		{apiProfileKind, "planner"},
	} {
		answer, refusal := server.hqProjectGroups(tc.kind)
		if refusal != nil || len(answer.Groups) != 3 {
			t.Fatalf("list %s = %+v, %+v", tc.kind, answer, refusal)
		}
		for _, group := range answer.Groups {
			if group.EditorChoices == nil {
				t.Fatalf("%s group has no editor choices", tc.kind)
			}
		}
		second := *answer.Groups[1].EditorChoices
		match := slices.IndexFunc(second, func(choice editorChoice) bool { return choice.Name == tc.name })
		if match < 0 || second[match].Group != answer.Groups[1].Project.Path.String() {
			t.Fatalf("the second project's %s choice = %+v", tc.kind, second)
		}
	}
}

func TestEditorSuggestionUsesTheCurrentDraftNames(t *testing.T) {
	f := newFixture(t)
	resp, body := f.api(t, f.server(t), "POST", "/api/settings/editor-suggestion", map[string]any{
		"operation": "new-member", "taken": []string{"lead-1", "lead-2"},
		"roles": []string{"lead", "builder"}, "profiles": []string{"coder", "assistant"},
	})
	if resp.StatusCode != 200 {
		t.Fatalf("editor suggestion: %d %s", resp.StatusCode, body)
	}
	var got editorSuggestion
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatal(err)
	}
	if got != (editorSuggestion{Name: "lead-3", Role: "lead", Profile: "coder"}) {
		t.Fatalf("editor suggestion = %+v", got)
	}
}

func TestAssignmentUsesTheReadableRoleWhenThePreferredRowCannotBeOpened(t *testing.T) {
	project := display.HQRef{Path: projectPath(t.TempDir())}
	role := apiItem{Name: "builder", Effective: "project", Summary: apiRoleSummary{},
		Places: map[string]apiPlace{"project": {Doc: r2Doc{Name: "builder"}, Problem: "unreadable"}}}
	global := apiItem{Name: "builder", Effective: "global", Summary: apiRoleSummary{},
		Places: map[string]apiPlace{"global": {Doc: r2Doc{Name: "builder", Title: "Build"}}}}
	groups := []HQGroup{{Project: &project, List: apiList{Items: []apiItem{role}}},
		{Global: true, List: apiList{Items: []apiItem{global}}}}
	projectEditorChoices(groups, true)
	visible, assignable := *groups[0].EditorChoices, *groups[0].AssignableRoles
	if len(visible) != 1 || visible[0].Group != project.Path.String() ||
		len(assignable) != 1 || assignable[0].Group != "global" || assignable[0].Title != "Build" {
		t.Fatalf("visible = %+v, assignable = %+v", visible, assignable)
	}
}
