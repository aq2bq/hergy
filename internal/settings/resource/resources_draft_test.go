package resource

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/agentcli"
	"github.com/aq2bq/hergy/internal/domain/document"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/settings/catalog"
	"github.com/aq2bq/hergy/internal/source"
)

func TestCopyDraftCheckWhenChosenRoleAppears(t *testing.T) {
	if err := i18n.Init(); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	global, local := filepath.Join(dir, "global"), filepath.Join(dir, "project", ".hergy")
	project, err := domainplace.NewProject(filepath.Dir(local))
	if err != nil {
		t.Fatal(err)
	}
	const role = "version: 1\ntitle: Builder\nsections: []\n"
	const team = "version: 1\ndescription: Sample team\nmembers:\n  - name: lead\n    role: builder\n    profile: fast\nturns:\n  - human -> lead\n  - lead -> human\n"
	write := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(local, "teams", "sample", "team.yaml"), team)
	write(filepath.Join(local, "roles", "builder.md"), role)
	dstRole := filepath.Join(global, "roles", "builder.md")
	reader := &roleAppearsAfterLookup{Disk: source.Disk{}, path: dstRole, create: func() { write(dstRole, role) }}
	cat := catalog.New(agentcli.ProfileRules{}, global, local, project, reader, func(p string) string { return p })
	scope := Scope{Catalog: cat, Global: cat.ForProject(project, global, filepath.Join(dir, "no-project-layer"))}
	in := DraftInput{Place: domainplace.Global(), Name: "sample", Base: &DraftBase{Place: domainplace.In(project), Name: "sample", Catalog: cat}, CarryRoles: []string{"builder"}}

	check := func(wantCarry bool) {
		t.Helper()
		got, bad := scope.CheckTemplateDraft(in, nil)
		if bad != nil {
			t.Fatal(bad)
		}
		for _, finding := range got.Findings {
			if finding.Field == "members[0].role" {
				t.Errorf("the chosen role blocked the copy: %s", finding.Text)
			}
		}
		if got.Carry == nil || slices.Contains(got.Carry.Roles, "builder") != wantCarry {
			t.Errorf("carry = %+v, want builder offered: %t (findings: %+v)", got.Carry, wantCarry, got.Findings)
		}
		if slices.Contains(got.Writes, dstRole) != wantCarry {
			t.Errorf("writes = %v, want builder planned: %t", got.Writes, wantCarry)
		}
	}
	check(true)
	check(false)
}

// The first destination lookup observes absence. Every live lookup after it
// sees the file, just as if another editor created it during the check.
type roleAppearsAfterLookup struct {
	source.Disk
	path   string
	create func()
}

func (r *roleAppearsAfterLookup) IsFile(doc document.Doc) bool {
	found := r.Disk.IsFile(doc)
	if doc.Path == r.path && r.create != nil {
		r.create()
		r.create = nil
	}
	return found
}

func TestStarterDraftCheckWhenChosenRoleAppears(t *testing.T) {
	if err := i18n.Init(); err != nil {
		t.Fatal(err)
	}
	global := t.TempDir()
	dstRole := filepath.Join(global, "roles", "builder.md")
	const myRole = "# Builder from another editor\n"
	createRole := func() {
		if err := os.MkdirAll(filepath.Dir(dstRole), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dstRole, []byte(myRole), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	reader := &roleAppearsAfterLookup{Disk: source.Disk{}, path: dstRole, create: createRole}
	cat := catalog.New(agentcli.ProfileRules{}, global, filepath.Join(global, "no-project-layer"), domainplace.Project{}, reader, func(p string) string { return p })
	scope := Scope{Catalog: cat}
	in := DraftInput{Place: domainplace.Global(), Name: "sample", New: true, StarterRoles: true}

	first, bad := scope.CheckTemplateDraft(in, nil)
	if bad != nil {
		t.Fatal(bad)
	}
	for _, finding := range first.Findings {
		if finding.Stops && strings.HasSuffix(finding.Field, ".role") {
			t.Errorf("a chosen starter role blocked the draft: %s", finding.Text)
		}
	}
	if !slices.Contains(first.Writes, dstRole) {
		t.Errorf("the first check should plan the missing role, writes = %v", first.Writes)
	}
	second, bad := scope.CheckTemplateDraft(in, nil)
	if bad != nil {
		t.Fatal(bad)
	}
	if slices.Contains(second.Writes, dstRole) {
		t.Errorf("the next check should see the new role, writes = %v", second.Writes)
	}

	if err := os.Remove(dstRole); err != nil {
		t.Fatal(err)
	}
	reader.create = createRole
	ref, err := NewRef(domainplace.Template, in.Place, in.Name)
	if err != nil {
		t.Fatal(err)
	}
	if _, bad := scope.SaveTemplateDraft(ref, in, nil, nil); bad != nil {
		t.Fatal(bad)
	}
	got, err := os.ReadFile(dstRole)
	if err != nil || string(got) != myRole {
		t.Errorf("save should keep the role created during validation: got %q, err %v", got, err)
	}
}
