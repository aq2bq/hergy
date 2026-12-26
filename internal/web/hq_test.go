package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/agentcli"

	"github.com/aq2bq/hergy/internal/display"
	"github.com/aq2bq/hergy/internal/display/hqprogress"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/settings/catalog"
	"github.com/aq2bq/hergy/internal/source"
)

// fakeHQ is a headquarters reading a test writes: the projects it lists, and the
// catalog each one reads. It answers no start: the screens' reads are what these
// tests are about.
type fakeHQ struct {
	projects display.HQProjects
	cats     map[domainplace.Project]*catalog.Catalog
	global   *catalog.Catalog
	// running is what GET /api/hq/running answers; empty is herdr with nothing
	// running.
	running display.HQRunning
}

func (f fakeHQ) Projects(_ context.Context) (display.HQProjects, error) { return f.projects, nil }
func (f fakeHQ) AddProject(path string, _ int) (display.HQProjects, error) {
	next := f.projects
	next.Projects = append(next.Projects, display.HQProject{Path: projectPath(path), Listed: true})
	return next, nil
}
func (f fakeHQ) RemoveProject(string) (display.HQProjects, int, error) { return f.projects, 0, nil }
func (f fakeHQ) Running(_ context.Context) display.HQRunning {
	if f.running.Instances != nil {
		return f.running
	}
	return display.HQRunning{Rex: display.ActivityNote{OK: true}}
}
func (f fakeHQ) Workspaces(_ context.Context) display.HQWorkspaces { return display.HQWorkspaces{} }
func (f fakeHQ) LaunchOptions(domainplace.Input, string, string) (display.HQLaunchOptions, error) {
	return display.HQLaunchOptions{}, nil
}
func (f fakeHQ) StartLaunch(display.HQLaunchIn) (hqprogress.Launch, error) {
	return hqprogress.Launch{}, nil
}
func (f fakeHQ) LaunchState(string) (hqprogress.Launch, bool)  { return hqprogress.Launch{}, false }
func (f fakeHQ) CancelLaunch(string) (hqprogress.Launch, bool) { return hqprogress.Launch{}, false }
func (f fakeHQ) Stop(string) (display.HQDown, error)           { return display.HQDown{}, nil }

type launchHQ struct {
	fakeHQ
	started []display.HQLaunchIn
}

func (f *launchHQ) StartLaunch(in display.HQLaunchIn) (hqprogress.Launch, error) {
	f.started = append(f.started, in)
	return hqprogress.Launch{
		ID: "l-1", Action: display.ActionLaunch, Instance: in.Template, Template: in.Template,
		Place: in.Place.String(), Project: projectPath(string(in.Project)), ProjectName: "proj",
		Workspace: hqprogress.Workspace{ID: "w-1", Label: "workspace"}, Tab: hqprogress.Tab{ID: "t-1", Label: in.Template},
		Phase: "starting", Steps: []hqprogress.Step{}, Error: "",
	}, nil
}

func (f fakeHQ) ProjectCatalog(path domainplace.Project) (*catalog.Catalog, error) {
	if cat, ok := f.cats[path]; ok {
		return cat, nil
	}
	return nil, &display.HQError{Status: http.StatusUnprocessableEntity, Text: "not listed"}
}

func (f fakeHQ) GlobalCatalog() *catalog.Catalog { return f.global }

// hqServer is a server over the fixture with a headquarters that lists this
// project.
func (f *fixture) hqServer(t *testing.T) *Server {
	t.Helper()
	server := f.server(t)
	hq := fakeHQ{
		projects: display.HQProjects{
			Mode:    "current",
			Current: display.HQProject{Path: projectPath(f.proj), Name: "proj", Listed: true},
			Projects: []display.HQProject{
				{Path: projectPath(f.proj), Name: "proj", Listed: true},
			},
			Global: display.HQGlobal{Path: f.global, Display: "~/.config/hergy"},
		},
		cats:   map[domainplace.Project]*catalog.Catalog{projectPath(f.proj): f.catalog()},
		global: catalog.New(agentcli.ProfileRules{}, f.global, filepath.Join(f.global, "no-local"), projectPath(f.proj), source.Disk{}, func(p string) string { return p }),
	}
	server.hq = hq
	server.projects = hq
	return server
}

// TestHQProjectsIsServed: GET /api/hq/projects answers the headquarters reading.
func TestHQProjectsIsServed(t *testing.T) {
	f := newFixture(t)
	resp, body := f.get(t, f.hqServer(t), "/api/hq/projects")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/hq/projects answers %d: %s", resp.StatusCode, body)
	}
	var got display.HQProjects
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatal(err)
	}
	if got.Mode != "current" || got.Current.Path.String() != f.proj {
		t.Errorf("projects = %+v", got)
	}
}

// TestHQWithoutAReadingAnswers503: a server built without a headquarters does not
// show a made-up list.
func TestHQWithoutAReadingAnswers503(t *testing.T) {
	f := newFixture(t)
	resp, _ := f.get(t, f.server(t), "/api/hq/projects")
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("GET /api/hq/projects without a reading answers %d, want 503", resp.StatusCode)
	}
}

// TestHQLaunchAcceptsOmittedNameAndOneWorkspaceChoice: the server derives an
// omitted name from the template, and a launch chooses either an existing or
// a new workspace (n-e3de).
func TestHQLaunchAcceptsOmittedNameAndOneWorkspaceChoice(t *testing.T) {
	f := newFixture(t)
	server := f.hqServer(t)
	hq := &launchHQ{fakeHQ: server.hq.(fakeHQ)}
	server.hq = hq

	for _, tc := range []struct {
		name      string
		workspace map[string]string
	}{
		{name: "existing workspace", workspace: map[string]string{"id": "w-1"}},
		{name: "new workspace", workspace: map[string]string{"new": "fresh"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			payload := map[string]any{
				"project": f.proj, "definition": "demo", "place": "project", "workspace": tc.workspace,
			}
			resp, body := f.api(t, server, http.MethodPost, "/api/hq/launch", payload)
			if resp.StatusCode != http.StatusAccepted {
				t.Fatalf("POST /api/hq/launch answers %d: %s", resp.StatusCode, body)
			}
		})
	}
	if len(hq.started) != 2 {
		t.Fatalf("the headquarters received %d starts, want 2", len(hq.started))
	}
	for _, in := range hq.started {
		if in.Name != "" {
			t.Errorf("omitted name decoded as %q, want empty for the default", in.Name)
		}
	}
	if got := hq.started[0].Workspace; got.ID != "w-1" || got.New != "" {
		t.Errorf("existing workspace request = %+v", got)
	}
	if got := hq.started[1].Workspace; got.New != "fresh" || got.ID != "" {
		t.Errorf("new workspace request = %+v", got)
	}
}

// TestHQTeamsGroupsTheProjectAndTheGlobalLayer: the group of a project holds only
// that project's rows, and the global group comes last with what it defines
// (d-73fc).
func TestHQTeamsGroupsTheProjectAndTheGlobalLayer(t *testing.T) {
	f := newFixture(t)
	global := filepath.Join(f.global, "teams", "docs")
	if err := os.MkdirAll(global, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(global, "team.yaml"), []byte("version: 1\ndescription: global docs\nmembers:\n  - name: lead\n    role: lead\n    profile: coder\nturns:\n  - human -> lead\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	resp, body := f.get(t, f.hqServer(t), "/api/hq/teams")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/hq/teams answers %d: %s", resp.StatusCode, body)
	}
	var got HQGroups
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Groups) != 2 {
		t.Fatalf("groups = %+v", got.Groups)
	}
	project, globalGroup := got.Groups[0], got.Groups[1]
	if project.Project == nil || project.Project.Path.String() != f.proj || len(project.List.Items) != 1 {
		t.Errorf("the project's group = %+v", project)
	}
	if !globalGroup.Global || len(globalGroup.List.Items) != 1 || globalGroup.List.Items[0].Name != "docs" {
		t.Errorf("the global group = %+v", globalGroup)
	}
	for _, item := range project.List.Items {
		if _, ok := item.Places["project"]; !ok {
			t.Errorf("a project row carries %v", item.Places)
		}
	}
}

// TestAScreenReadsOneProjectWithProject: a GET with project= reads that project's
// catalog, which is how the UI reads another listed project's row.
func TestAScreenReadsOneProjectWithProject(t *testing.T) {
	f := newFixture(t)
	other := filepath.Join(f.root, "other")
	if err := os.MkdirAll(filepath.Join(other, ".hergy", "teams", "ledger"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(other, ".hergy", "teams", "ledger", "team.yaml"), []byte("version: 1\ndescription: ledger\nmembers:\n  - name: lead\n    role: lead\n    profile: coder\nturns:\n  - human -> lead\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	server := f.hqServer(t)
	hq := server.hq.(fakeHQ)
	hq.cats[projectPath(other)] = catalog.New(agentcli.ProfileRules{}, f.global, filepath.Join(other, ".hergy"), projectPath(other), source.Disk{}, func(p string) string { return p })
	server.hq = hq
	server.projects = hq

	resp, body := f.get(t, server, "/api/team?project="+other)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/team?project= answers %d: %s", resp.StatusCode, body)
	}
	if !strings.Contains(body, `"ledger"`) {
		t.Fatalf("the other project's template is not in the answer: %s", body)
	}
}

// TestAHQWriteNeedsTheToken: the headquarters' writes keep the boundary's
// promises (spec-boundary 5).
func TestAHQWriteNeedsTheToken(t *testing.T) {
	f := newFixture(t)
	server := f.hqServer(t)
	server.addr = "127.0.0.1:8787"
	req := httptest.NewRequest(http.MethodPost, "/api/hq/projects", strings.NewReader(`{"path":"/tmp"}`))
	req.Host = "127.0.0.1:8787"
	rec := httptest.NewRecorder()
	server.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Errorf("POST /api/hq/projects without a token answers %d, want 403", rec.Code)
	}
}

// removalHQ records the path a DELETE names.
type removalHQ struct {
	fakeHQ
	path string
}

func (r *removalHQ) RemoveProject(path string) (display.HQProjects, int, error) {
	r.path = path
	projects, err := r.Projects(context.Background())
	return projects, 0, err
}

func (r *removalHQ) AddProject(string, int) (display.HQProjects, error) {
	return r.Projects(context.Background())
}

// TestHQRemoveProjectReadsPath: DELETE /api/hq/projects carries the directory in// ?path=, as api.md writes it, and answers the project list (r-b7e1).
func TestHQRemoveProjectReadsPath(t *testing.T) {
	f := newFixture(t)
	server := f.hqServer(t)
	base := server.hq.(fakeHQ)
	recorder := &removalHQ{fakeHQ: base}
	server.hq = recorder
	server.projects = recorder
	server.addr = "127.0.0.1:8787"
	target := filepath.Join(f.root, "ledger")
	req := httptest.NewRequest(http.MethodDelete, "/api/hq/projects?path="+url.QueryEscape(target), nil)
	req.Host = "127.0.0.1:8787"
	req.Header.Set("X-Hergy-Token", server.token)
	rec := httptest.NewRecorder()
	server.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("DELETE /api/hq/projects answers %d: %s", rec.Code, rec.Body.String())
	}
	if recorder.path != target {
		t.Errorf("the handler removed %q, want %q", recorder.path, target)
	}
	if !strings.Contains(rec.Body.String(), `"mode"`) {
		t.Errorf("the answer is not the project list: %s", rec.Body.String())
	}
	// Position 0 is a position: an answer that dropped it left 取り消す unable to
	// put the first project back at the head (d-2cce).
	if !strings.Contains(rec.Body.String(), `"removed_at":0`) {
		t.Errorf("the answer does not name the head as the position: %s", rec.Body.String())
	}
}

// TestHQBandCountsEveryGroup: the band's three numbers are the listed projects'
// and the global layer's, not the one project serve was started in (spec 2 章).
func TestHQBandCountsEveryGroup(t *testing.T) {
	f := newFixture(t)
	other := filepath.Join(f.root, "other")
	writeOtherTeam(t, other)
	global := filepath.Join(f.global, "teams", "docs")
	if err := os.MkdirAll(global, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(global, "team.yaml"), []byte("version: 1\ndescription: global docs\nmembers:\n  - name: lead\n    role: lead\n    profile: coder\nturns:\n  - human -> lead\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	server := f.hqServer(t)
	hq := server.hq.(fakeHQ)
	hq.projects = display.HQProjects{
		Mode:    "listed",
		Current: display.HQProject{Path: projectPath(f.proj), Name: "proj", Listed: true},
		Projects: []display.HQProject{
			{Path: projectPath(f.proj), Name: "proj", Listed: true, Templates: 1, Roles: 2, Profiles: 2},
			{Path: projectPath(other), Name: "other", Listed: true, Templates: 1, Roles: 1, Profiles: 0},
		},
		Global: display.HQGlobal{Path: f.global, Display: "~/.config/hergy", Templates: 1, Roles: 3, Profiles: 2},
	}
	hq.cats[projectPath(other)] = catalog.New(agentcli.ProfileRules{}, f.global, filepath.Join(other, ".hergy"), projectPath(other), source.Disk{}, func(p string) string { return p })
	server.hq, server.projects = hq, hq

	nav := server.navOf("teams")
	if nav.HQ == nil || nav.HQ.Mode != "listed" || nav.HQ.N != 2 {
		t.Fatalf("the band's headquarters part = %+v", nav.HQ)
	}
	if nav.Teams != 3 || nav.Roles != 6 || nav.Profiles != 4 {
		t.Errorf("the band's counts = %d/%d/%d, want the two projects' and the global layer's", nav.Teams, nav.Roles, nav.Profiles)
	}
}

// writeOtherTeam writes one project with a team template of its own.
func writeOtherTeam(t *testing.T, dir string) {
	t.Helper()
	team := filepath.Join(dir, ".hergy", "teams", "ledger-dev")
	if err := os.MkdirAll(team, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(team, "team.yaml"), []byte("version: 1\ndescription: ledger\nmembers:\n  - name: lead\n    role: lead\n    profile: coder\nturns:\n  - human -> lead\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestAScreenCarriesTheProjectGroups: the three list screens carry the groups of
// every listed project and the global layer, so the rows stand under their
// project (spec 4 章).
func TestAScreenCarriesTheProjectGroups(t *testing.T) {
	f := newFixture(t)
	server := f.hqServer(t)
	for _, target := range []string{"/teams", "/roles", "/profiles"} {
		resp, body := f.get(t, server, target)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s answers %d: %s", target, resp.StatusCode, body)
		}
		if !strings.Contains(body, `"hq":{"projects"`) {
			t.Errorf("GET %s carries no headquarters groups: %s", target, body)
		}
	}
}

// TestTheBandSaysHowManyProjects: the band's crumb names the number of listed
// projects; without projects: it keeps the one project and the way to list more
// (spec 2 章).
func TestTheBandSaysHowManyProjects(t *testing.T) {
	f := newFixture(t)
	server := f.hqServer(t)
	_, body := f.get(t, server, "/teams")
	if !strings.Contains(body, "ほかのプロジェクトも並べる") {
		t.Errorf("a serve without projects: carries no way to list more: %s", body)
	}
	if !strings.Contains(body, `id="hq-q"`) {
		t.Errorf("the band carries no search field: %s", body)
	}
}

// TestHQRunningCarriesWhyATemplateCannotBeBuilt: a running team whose
// template does not build answers its reason in error (r-fc16), and that
// answer goes through the API, so openapi.yaml holds the field (n-e3de).
func TestHQRunningCarriesWhyATemplateCannotBeBuilt(t *testing.T) {
	f := newFixture(t)
	hq := fakeHQ{running: display.HQRunning{Rex: display.ActivityNote{OK: true}, Instances: []display.HQRunningInstance{{
		Instance: fixtureTeam("core"), Template: "core", Place: "project", Project: projectPath(f.proj), ProjectName: "proj",
		Members: []display.HQMember{{Name: "lead", Agent: "core-lead", Live: true, State: "idle"}},
		Workers: []display.HQWorker{}, Waiting: []string{}, NotUp: []string{},
		Error: "ロール名「進行管理」は使えません",
	}}}}
	server := f.server(t)
	server.hq = hq
	resp, body := f.api(t, server, http.MethodGet, "/api/hq/running", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, "進行管理") {
		t.Fatalf("GET /api/hq/running = %d %s", resp.StatusCode, body)
	}
}

// TestAProjectGroupDoesNotGrowAGlobalRoleRow: a role whose document stands in
// the global layer, named by a project's member, is not a row of that project's
// group; and a group's rows are the rows its own layer's count reads (r-ea17).
func TestAProjectGroupDoesNotGrowAGlobalRoleRow(t *testing.T) {
	f := newFixture(t)
	roleDir := filepath.Join(f.global, "roles")
	if err := os.MkdirAll(roleDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(roleDir, "shared-only.md"), []byte("# shared\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	team := filepath.Join(f.proj, ".hergy", "teams", "named")
	if err := os.MkdirAll(team, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(team, "team.yaml"), []byte("version: 1\ndescription: named\nmembers:\n  - name: lead\n    role: shared-only\n    profile: coder\nturns:\n  - human -> lead\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	server := f.hqServer(t)
	hq := server.hq.(fakeHQ)
	hq.projects = display.HQProjects{
		Mode:    "listed",
		Current: display.HQProject{Path: projectPath(f.proj), Name: "proj", Listed: true},
		Projects: []display.HQProject{
			{Path: projectPath(f.proj), Name: "proj", Listed: true},
		},
		Global: display.HQGlobal{Path: f.global, Display: "~/.config/hergy"},
	}
	server.hq, server.projects = hq, hq
	group, refusal := server.hqKindGroup(apiRoleKind, hq.projects.Current)
	if refusal != nil {
		t.Fatalf("the project's role group: %+v", refusal)
	}
	for _, item := range group.List.Items {
		if item.Name == "shared-only" {
			t.Errorf("the project's group draws the global layer's role as a row")
		}
	}
	_, want, _ := catalog.CountRows(server.cat, source.LayerLocal)
	if len(group.List.Items) != want {
		t.Errorf("the group draws %d role rows, the project's own count is %d", len(group.List.Items), want)
	}
}
