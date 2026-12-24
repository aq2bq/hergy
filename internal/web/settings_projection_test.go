package web

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/aq2bq/hergy/internal/settings/profilecheck"
)

func TestSettingsProjectionUsesTheDefinitionScopeForProfileChoices(t *testing.T) {
	project := p2File{entries: []profilecheck.Entry{{Name: "shared", Kind: "local"}, {Name: "local-only", Kind: "local"}}}
	global := p2File{entries: []profilecheck.Entry{{Name: "global-only", Kind: "global"}, {Name: "shared", Kind: "global"}}}
	local, localKinds := p2Resolved(p2Def{local: true}, project, global)
	if want := []p2Option{{Name: "shared", Kind: "local"}, {Name: "local-only", Kind: "local"}, {Name: "global-only", Kind: "global"}}; !slices.Equal(local, want) || localKinds["shared"] != "local" {
		t.Fatalf("local definition's options = %+v, kinds = %+v", local, localKinds)
	}
	shared, globalKinds := p2Resolved(p2Def{}, project, global)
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
