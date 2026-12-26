package app

import (
	"path/filepath"
	"reflect"
	"testing"

	"github.com/aq2bq/hergy/internal/source"
	"github.com/aq2bq/hergy/internal/staffing/statefile/launchlog"
)

func TestWorkspaceHistorySurvivesLaterOperations(t *testing.T) {
	for _, command := range []string{launchlog.CommandRefresh, launchlog.CommandReprompt, launchlog.CommandApply} {
		t.Run(command, func(t *testing.T) {
			f, env, _ := hqFixture(t)
			log := launchlog.At(filepath.Join(f.state, "hergy", "launches"))
			path := projectPath(filepath.Join(f.proj, ".hergy", "teams", "core", "team.yaml"))
			if err := log.Append(launchlog.Record{Command: command, Instance: "core", Project: env.ProjectRoot.String(), TeamYAML: path.String()}); err != nil {
				t.Fatal(err)
			}
			h := newActivityRead(env).hq
			t.Run("project", func(t *testing.T) {
				got, found := h.projectFacts(t.Context(), h.launchRecords(), h.act.projectViews()).last[env.ProjectRoot]
				if !found || got.WorkspaceID != hqProjectSession {
					t.Fatalf("latest project launch = %+v found=%t; want workspace w1", got, found)
				}
			})
			t.Run("definition", func(t *testing.T) {
				got, found, err := launchlog.Latest(path)
				if err != nil || !found || got.WorkspaceID != hqProjectSession {
					t.Fatalf("latest definition launch = %+v found=%t err=%v; want workspace w1", got, found, err)
				}
			})
			t.Run("start sheet", func(t *testing.T) {
				got := h.lastWorkspaceOf(session{}, path)
				if got == nil || got.ID != hqProjectSession {
					t.Fatalf("last workspace = %+v; want w1", got)
				}
			})
		})
	}
}

func TestLegacyHireCannotBecomeProjectTeamOrWorkspaceHistory(t *testing.T) {
	f, env, _ := hqFixture(t)
	log := launchlog.At(filepath.Join(f.state, "hergy", "launches"))
	path := projectPath(filepath.Join(f.proj, ".hergy", "teams", "core", "team.yaml"))
	h := newActivityRead(env).hq
	before, _ := launchlog.Projects(h.launchRecords())
	for _, project := range []string{f.proj, t.TempDir()} {
		// These old entries carry real launch identity fields. Skipping empty team
		// or definition names is insufficient to keep them out of history.
		if err := log.Append(launchlog.Record{Command: "hire", Instance: "legacy-alias", Project: project, TeamYAML: path.String(), Workspace: "proj-dev", WorkspaceID: hqProjectSession}); err != nil {
			t.Fatal(err)
		}
	}
	if got, _ := launchlog.Projects(h.launchRecords()); !reflect.DeepEqual(got, before) {
		t.Fatalf("hire introduced a project: got=%v want=%v", got, before)
	}
	if got, found := h.projectFacts(t.Context(), h.launchRecords(), h.act.projectViews()).last[env.ProjectRoot]; !found || got.Instance != "core" {
		t.Fatalf("hire replaced project history: %+v %t", got, found)
	}
	if got := launchlog.LastInstancesByWorkspace(h.launchRecords())["proj-dev"]; got != "core" {
		t.Fatalf("hire replaced workspace team: %q", got)
	}
	if got := h.lastWorkspaceOf(session{}, path); got == nil || got.ID != hqProjectSession {
		t.Fatalf("hire replaced definition workspace: %+v", got)
	}
	r, err := ReadTemplate(env.Catalog(source.Disk{}), env.ProjectRoot, "core", "core")
	if err != nil {
		t.Fatal(err)
	}
	names := RecordedInstanceNames(r.Instance.Template)
	if len(names) != 1 || names[0].String() != "core" {
		t.Fatalf("hire introduced an alias: %+v", names)
	}
}
