package catalog

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/aq2bq/hergy/internal/agentcli"

	"github.com/aq2bq/hergy/internal/source"
)

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestCountsAreOneLayersOwn: a project that shadows a global name counts it on
// each side, because the headquarters shows every project's own size (d-73fc).
func TestCountsAreOneLayersOwn(t *testing.T) {
	global := t.TempDir()
	local := t.TempDir()
	for _, one := range []struct{ dir, place string }{{global, "global"}, {local, "project"}} {
		writeFile(t, filepath.Join(one.dir, "teams", "core", "team.yaml"), "version: 1\n")
		writeFile(t, filepath.Join(one.dir, "roles", "lead.md"), "version: 1\n")
		writeFile(t, filepath.Join(one.dir, "profiles.yaml"), "version: 1\nprofiles:\n  fast:\n    kind: claude\n")
	}
	writeFile(t, filepath.Join(local, "roles", "builder.md"), "# builder\n")
	cat := New(agentcli.ProfileRules{}, global, local, projectPath(local), source.Disk{}, func(p string) string { return p })
	defs, roles, profiles := CountRows(cat, source.LayerLocal)
	if defs != 1 || roles != 2 || profiles != 1 {
		t.Errorf("Counts(project) = %d, %d, %d, want 1, 2, 1", defs, roles, profiles)
	}
	if !cat.HoldsTemplate("core", source.LayerLocal) || !cat.HoldsRole("builder", source.LayerLocal) || !cat.HoldsProfile("fast", source.LayerLocal) {
		t.Error("a name the project holds was not found there")
	}
	if cat.HoldsTemplate("core", source.LayerGlobal) == false {
		t.Error("the global layer lost its own core")
	}
}

// TestListedRolesCountsTheRowsTheListDraws: the band's number is the list's
// rows (r-929e): a legacy .yaml row and a name only a member names stand on the
// project's side, and a name in both layers is one row on each side.
func TestListedRolesCountsTheRowsTheListDraws(t *testing.T) {
	global := t.TempDir()
	local := t.TempDir()
	writeFile(t, filepath.Join(local, "roles", "lead.md"), "# lead\n")
	writeFile(t, filepath.Join(local, "roles", "builder.md"), "# builder\n")
	writeFile(t, filepath.Join(local, "roles", "old.yaml"), "version: 1\n")
	writeFile(t, filepath.Join(global, "roles", "lead.md"), "# lead\n")
	writeFile(t, filepath.Join(global, "roles", "docs.md"), "# docs\n")
	writeFile(t, filepath.Join(local, "teams", "core", "team.yaml"), "version: 1\nmembers:\n  - name: a\n    role: ghost\n    profile: fast\n")
	cat := New(agentcli.ProfileRules{}, global, local, projectPath(local), source.Disk{}, func(p string) string { return p })
	if got := len(cat.shownRows(KindRole, source.LayerLocal)); got != 4 {
		t.Errorf("ListedRoles(project) = %d, want 4 (lead, builder, old, ghost)", got)
	}
	if got := len(cat.shownRows(KindRole, source.LayerGlobal)); got != 2 {
		t.Errorf("ListedRoles(global) = %d, want 2 (lead, docs)", got)
	}
	if _, counts, _ := CountRows(cat, source.LayerLocal); counts != 4 {
		t.Fatalf("Counts(project).roles = %d, want the row count 4", counts)
	}
}

// TestListedRolesLeavesOutUnreadableDocuments: the list drops a document it
// cannot read, so the count drops it too (r-929e).
func TestListedRolesLeavesOutUnreadableDocuments(t *testing.T) {
	global := t.TempDir()
	local := t.TempDir()
	writeFile(t, filepath.Join(local, "roles", "good.md"), "# good\n")
	bad := filepath.Join(local, "roles", "bad.md")
	writeFile(t, bad, "# bad\n")
	if err := os.Chmod(bad, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(bad, 0o644) })
	cat := New(agentcli.ProfileRules{}, global, local, projectPath(local), source.Disk{}, func(p string) string { return p })
	if got := len(cat.shownRows(KindRole, source.LayerLocal)); got != 2 {
		t.Errorf("role rows (project) = %d, want 2 (good and bad)", got)
	}
	if _, counts, _ := CountRows(cat, source.LayerLocal); counts != 2 {
		t.Fatalf("Counts(project).roles = %d, want the row count 2", counts)
	}
}

// TestListedRowsAreTheRowsTheListsDraw: one name in one place is one row, for
// each kind; the counts are those rows (r-ea17, d-4d88).
func TestListedRowsAreTheRowsTheListsDraw(t *testing.T) {
	global := t.TempDir()
	local := t.TempDir()
	// Team templates: one in each layer, one of them without a readable team.yaml.
	writeFile(t, filepath.Join(local, "teams", "core", "team.yaml"), "version: 1\n")
	writeFile(t, filepath.Join(local, "teams", "broken", "team.yaml"), "not: [a team")
	writeFile(t, filepath.Join(global, "teams", "shared", "team.yaml"), "version: 1\n")
	// Roles: one in each layer, a legacy .yaml, a named-only name, and one
	// document that cannot be read.
	writeFile(t, filepath.Join(local, "roles", "lead.md"), "# lead\n")
	writeFile(t, filepath.Join(local, "roles", "old.yaml"), "version: 1\n")
	writeFile(t, filepath.Join(global, "roles", "shared.md"), "# shared\n")
	writeFile(t, filepath.Join(local, "roles", "bad.md"), "# bad\n")
	if err := os.Chmod(filepath.Join(local, "roles", "bad.md"), 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(local, "roles", "bad.md"), 0o644) })
	writeFile(t, filepath.Join(local, "teams", "ghost", "team.yaml"), "version: 1\nmembers:\n  - name: a\n    role: ghost\n    profile: fast\n")
	// Profiles: one in each layer.
	writeFile(t, filepath.Join(local, "profiles.yaml"), "version: 1\nprofiles:\n  fast:\n    kind: claude\n")
	writeFile(t, filepath.Join(global, "profiles.yaml"), "version: 1\nprofiles:\n  shared:\n    kind: claude\n")
	cat := New(agentcli.ProfileRules{}, global, local, projectPath(local), source.Disk{}, func(p string) string { return p })

	if got := len(cat.shownRows(KindTeam, source.LayerLocal)); got != 3 {
		t.Errorf("team rows (project) = %d, want 3 (core, broken, ghost)", got)
	}
	if got := len(cat.shownRows(KindTeam, source.LayerGlobal)); got != 1 {
		t.Errorf("team rows (global) = %d, want 1 (shared)", got)
	}
	// lead, old (legacy), ghost (no document), and bad.md, which cannot be read:
	// every row stands and is counted (d-17ab, answer A to q-a8a3).
	if got := len(cat.shownRows(KindRole, source.LayerLocal)); got != 4 {
		t.Errorf("role rows (project) = %d, want 4 (lead, old, ghost, bad)", got)
	}
	if got := len(cat.shownRows(KindRole, source.LayerGlobal)); got != 1 {
		t.Errorf("role rows (global) = %d, want 1 (shared)", got)
	}
	if got := len(cat.shownRows(KindProfile, source.LayerLocal)); got != 1 {
		t.Errorf("profile rows (project) = %d, want 1 (fast)", got)
	}
	if got := len(cat.shownRows(KindProfile, source.LayerGlobal)); got != 1 {
		t.Errorf("profile rows (global) = %d, want 1 (shared)", got)
	}
	// The counts are those rows, and nothing else.
	defs, roles, profiles := CountRows(cat, source.LayerLocal)
	if defs != 3 || roles != 4 || profiles != 1 {
		t.Errorf("Counts(project) = %d, %d, %d, want the rows 3, 4, 1", defs, roles, profiles)
	}
}

// TestAProfilesFileThatCannotBeReadStandsAsOneRow: the file the list could not
// read is one row named after the file, with the reason, and the band counts it
// (r-ea17, d-17ab). A file that cannot be read as profiles.yaml is the same.
func TestAProfilesFileThatCannotBeReadStandsAsOneRow(t *testing.T) {
	global := t.TempDir()
	local := t.TempDir()
	writeFile(t, filepath.Join(local, "profiles.yaml"), "version: 1\nprofiles:\n  fast:\n    kind: claude\n")
	if err := os.Chmod(filepath.Join(local, "profiles.yaml"), 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(local, "profiles.yaml"), 0o644) })
	cat := New(agentcli.ProfileRules{}, global, local, projectPath(local), source.Disk{}, func(p string) string { return p })

	rows := cat.shownRows(KindProfile, source.LayerLocal)
	if len(rows) != 1 {
		t.Fatalf("profile rows = %d, want 1 (the file)", len(rows))
	}
	if rows[0].Name != "profiles.yaml" {
		t.Errorf("row name = %q, want profiles.yaml", rows[0].Name)
	}
	if ok, why := cat.readableOf(rows[0]); ok || why == "" {
		t.Errorf("ReadableOf = %v, %q, want false and the reason", ok, why)
	}
	if _, _, profiles := CountRows(cat, source.LayerLocal); profiles != 1 {
		t.Errorf("Counts(project).profiles = %d, want 1", profiles)
	}

	// A file that reads, but not as profiles.yaml, is the same row.
	if err := os.Chmod(filepath.Join(local, "profiles.yaml"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(local, "profiles.yaml"), "not: [a file")
	rows = cat.shownRows(KindProfile, source.LayerLocal)
	if len(rows) != 1 {
		t.Fatalf("profile rows = %d, want 1 (the broken file)", len(rows))
	}
	if ok, why := cat.readableOf(rows[0]); ok || why == "" {
		t.Errorf("ReadableOf = %v, %q, want false and the reason", ok, why)
	}
}

func TestCountsFollowVersions(t *testing.T) {
	cat, memo := cacheCatalog(t)
	local := cat.LayerDir(source.LayerLocal)
	global := cat.LayerDir(source.LayerGlobal)
	empty := filepath.Join(local, "teams", "empty")
	if err := os.Mkdir(empty, 0o755); err != nil {
		t.Fatal(err)
	}

	var counts Counts
	read := func(defs, roles, profiles int) {
		t.Helper()
		d, r, p := counts.Read(cat, source.LayerLocal, make(source.FileChecks))
		if d != defs || r != roles || p != profiles {
			t.Fatalf("project counts = %d, %d, %d; want %d, %d, %d", d, r, p, defs, roles, profiles)
		}
	}
	read(1, 1, 1)
	memo.ResetStats()
	read(1, 1, 1)
	if opened, _, hits := memo.Stats(); opened+hits != 0 {
		t.Fatalf("unchanged count read %d settings files", opened+hits)
	}

	// A residual folder becomes a team template row without changing teams/ itself.
	writeFile(t, filepath.Join(empty, "notes.md"), "still here")
	read(2, 1, 1)
	// A template inside the same folder then contributes a named-only role.
	writeFile(t, filepath.Join(empty, "team.yaml"), "members:\n  - role: helper\n")
	read(2, 2, 1)
	// A global role of the same name moves that named-only row out of the project.
	writeFile(t, filepath.Join(global, "roles", "helper.md"), "# helper")
	read(2, 1, 1)

	path := filepath.Join(local, "profiles.yaml")
	writeFile(t, path, "version: 1\nprofiles:\n  a:\n    kind: claude\n  b:\n    kind: claude\n")
	read(2, 1, 2)
	if err := os.RemoveAll(empty); err != nil {
		t.Fatal(err)
	}
	read(1, 1, 2)
}
