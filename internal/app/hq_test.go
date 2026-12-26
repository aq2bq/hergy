package app

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/agentcli"

	"github.com/aq2bq/hergy/internal/rexclient/rexfixture"

	"github.com/aq2bq/hergy/internal/settings/environment"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"

	"github.com/aq2bq/hergy/internal/rexclient/rexid"

	"github.com/aq2bq/hergy/internal/app/teststate"
	"github.com/aq2bq/hergy/internal/display"
	"github.com/aq2bq/hergy/internal/display/hqprogress"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/source"
	"github.com/aq2bq/hergy/internal/staffing/progress"
	"github.com/aq2bq/hergy/internal/staffing/statefile/launchlog"
)

const (
	hqProjectSession = "session:01a27827-3a32-7de2-8311-7bab3356b0b1"
	hqLedgerSession  = "session:01a27827-3a32-7de2-8311-7bab3356b0b2"
	hqScratchSession = "session:01a27827-3a32-7de2-8311-7bab3356b0b3"
)

func hqRexFixture(t *testing.T) {
	t.Helper()
	store, err := staffingfile.Open()
	if err != nil {
		t.Fatal(err)
	}
	const windowID = "window:01a27827-3a5c-74e5-a45d-90b85942a5e0"
	window, _ := rexid.ParseWindow(windowID)
	block, _ := rexid.ParseBlock(testRexBlock)
	for _, label := range []string{"core", "ledger"} {
		run := teamState(t, label)
		a, err := store.NewRexAttempt(run.Name(), run.Generation(), label+"-lead", agentkind.FromProfile("claude"))
		if err != nil {
			t.Fatal(err)
		}
		if err := store.PlaceRexAttempt(run.Name(), run.Generation(), a, window, block); err != nil {
			t.Fatal(err)
		}
	}
	rexfixture.RexSocket(t, func(request rexfixture.RexRequest) string {
		switch request.Method {
		case "session.attach_all", "session.list":
			return fmt.Sprintf(`{"sessions":[{"session_id":%q,"label":"proj-dev"},{"session_id":%q,"label":"ledger-dev"},{"session_id":%q,"label":"scratch"}]}`, hqProjectSession, hqLedgerSession, hqScratchSession)
		case "session.view":
			label := ""
			switch request.Payload.Session {
			case hqScratchSession:
				label = "core"
			case hqLedgerSession:
				label = "ledger"
			}
			return fmt.Sprintf(`{"session_id":%q,"windows":[{"window_id":%q,"label":%q,"layers":[{"blocks":[{"block_id":%q,"label":%q}]}]}]}`, request.Payload.Session, windowID, label, testRexBlock, label+"-lead")
		case "com.superlogical.terminal.process":
			return `{"foreground":{"pid":31,"name":"claude"}}`
		case "com.superlogical.terminal.program_status":
			status := "idle"
			if request.Payload.Session == hqScratchSession {
				status = "blocked"
			}
			return fmt.Sprintf(`{"records":[{"app":"claude-code","state":%q,"owner":{"pid":31,"name":"claude"}}]}`, status)
		}
		return ""
	})
	script := fmt.Sprintf(`#!/bin/sh
shift 2
case "$*" in
  "ls --json") echo '{"sessions":[{"session_id":"%[1]s","label":"proj-dev"},{"session_id":"%[2]s","label":"ledger-dev"},{"session_id":"%[3]s","label":"scratch"}]}' ;;
  "api call -s %[3]s session.view") echo '{"session_id":"%[3]s","windows":[{"window_id":"%[4]s","label":"core","layers":[{"blocks":[{"block_id":"%[5]s","label":"core-lead"}]}]}]}' ;;
  "api call -s %[2]s session.view") echo '{"session_id":"%[2]s","windows":[{"window_id":"%[4]s","label":"ledger","layers":[{"blocks":[{"block_id":"%[5]s","label":"ledger-lead"}]}]}]}' ;;
  "block call -s %[3]s -b %[5]s program_status") echo '{"records":[{"app":"claude-code","state":"blocked","owner":{"pid":31,"name":"claude"}}]}' ;;
  "block call -s %[2]s -b %[5]s program_status") echo '{"records":[{"app":"claude-code","state":"idle","owner":{"pid":31,"name":"claude"}}]}' ;;
  *" process") echo '{"foreground":{"pid":31,"name":"claude"}}' ;;
  *) exit 1 ;;
esac
`, hqProjectSession, hqLedgerSession, hqScratchSession, windowID, testRexBlock)
	file := filepath.Join(os.Getenv("REX_BIN_DIR"), "rex")
	if err := os.WriteFile(file, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
}

// hqFixture is the fixture with another project listed beside the current one,
// and a launch record of the team in each.
func hqFixture(t *testing.T) (*fixture, environment.Env, string) {
	t.Helper()
	f := newFixture(t)
	mustRun(t, "new", "core")
	other := filepath.Join(filepath.Dir(f.proj), "other")
	if err := os.MkdirAll(filepath.Dir(other), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := copyTree(filepath.Join(f.proj, ".hergy"), filepath.Join(other, ".hergy")); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(other, ".hergy", "teams", "core"), filepath.Join(other, ".hergy", "teams", "ledger")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(f.cfg, "hergy", "config.yaml"), "version: 1\nlang: ja\nprojects:\n  - "+f.proj+"\n  - "+other+"\n")
	log := launchlog.At(filepath.Join(f.state, "hergy", "launches"))
	for _, one := range []struct{ teamName, project string }{
		{"core", f.proj}, {"ledger", other},
	} {
		if err := teststate.Write(teststate.Instance{Name: one.teamName, Template: one.teamName, Project: one.project,
			WorkspaceID: map[string]string{f.proj: hqScratchSession, other: hqLedgerSession}[one.project], WorkspaceLabel: map[string]string{f.proj: "scratch", other: "ledger-dev"}[one.project]}); err != nil {
			t.Fatal(err)
		}
		if err := log.Append(launchlog.Record{
			Time: "2026-10-24T09:00:00+09:00", Command: launchlog.CommandUp,
			Project: one.project, Instance: one.teamName,
			TeamYAML:    filepath.Join(one.project, ".hergy", "teams", one.teamName, "team.yaml"),
			Workspace:   map[string]string{f.proj: "proj-dev", other: "ledger-dev"}[one.project],
			WorkspaceID: map[string]string{f.proj: hqProjectSession, other: hqLedgerSession}[one.project],
		}); err != nil {
			t.Fatal(err)
		}
	}
	hqRexFixture(t)
	env, err := environment.NewEnv(agentcli.ProfileRules{})
	if err != nil {
		t.Fatal(err)
	}
	return f, env, other
}

// TestProjectsReadsTheListedProjectsAndTheGlobalLayer: the headquarters returns
// the projects config.yaml lists, in its order, with their own counts, and the
// global layer once.
func TestProjectsReadsTheListedProjectsAndTheGlobalLayer(t *testing.T) {
	_, env, other := hqFixture(t)
	read := newActivityRead(env)
	read.now = func() time.Time { return activityNow }

	projects, err := read.Projects(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if projects.Mode != "listed" || len(projects.Projects) != 2 {
		t.Fatalf("Projects = %+v", projects)
	}
	if projects.Projects[0].Path != env.ProjectRoot || projects.Projects[1].Path.String() != other {
		t.Errorf("the order is %q, %q", projects.Projects[0].Path, projects.Projects[1].Path)
	}
	if projects.Current.Listed != true || projects.Current.Templates != 1 {
		t.Errorf("the current project = %+v", projects.Current)
	}
	if projects.Projects[1].Templates != 1 {
		t.Errorf("the other project's templates = %d, want 1", projects.Projects[1].Templates)
	}
	if projects.Global.Templates != len(catGlobalTemplates(t, env)) {
		t.Errorf("the global templates = %d", projects.Global.Templates)
	}
}

// TestActivityAndRunningAgreeAboutTheListedProjects: the activity screen and the
// headquarters read one judgement, so the same teams, states and workspaces come
// back from both (lead's addition 1).
func TestActivityAndRunningAgreeAboutTheListedProjects(t *testing.T) {
	_, env, other := hqFixture(t)
	read := newActivityRead(env)
	read.now = func() time.Time { return activityNow }

	list := read.List(t.Context())
	running := read.Running(t.Context())
	if len(list.Items) != 2 || len(running.Instances) != 2 {
		t.Fatalf("activity has %d rows, running has %d teams", len(list.Items), len(running.Instances))
	}
	states := map[string]string{}
	places := map[string]string{}
	for _, item := range list.Items {
		states[item.Name] = string(item.Summary.State)
		places[item.Name] = item.Place
		if item.Project.String() == "" || item.ProjectName == "" || item.Workspace.Label == "" {
			t.Errorf("a row does not say its project and workspace: %+v", item)
		}
	}
	for _, one := range running.Instances {
		if places[one.Instance.String()] != one.Place || one.Place != "project" {
			t.Errorf("%s: activity place %q and running place %q must both be project", one.Instance, places[one.Instance.String()], one.Place)
		}
		if !stateMatches(states[one.Instance.String()], one.Members) {
			t.Errorf("%s: running members %+v do not agree with the activity state %q", one.Instance, one.Members, states[one.Instance.String()])
		}
		if one.Instance.String() == "ledger" && one.Project.String() != other {
			t.Errorf("ledger belongs to %q, want %q", one.Project, other)
		}
	}
}

// stateMatches says the state the activity judged is one the running members can
// show: a team with a blocked member is answer, and one with no working member is
// stalled.
func stateMatches(state string, members []display.HQMember) bool {
	blocked, working := false, false
	for _, member := range members {
		blocked = blocked || member.State == "blocked"
		working = working || member.State == "active"
	}
	switch state {
	case "waiting-for-permission":
		return blocked
	case "working":
		return working && !blocked
	case "stalled", "handed":
		return !blocked
	}
	return false
}

// TestProjectCatalogRefusesAProjectNobodyListed: a screen reads and writes only
// the listed projects (or the one serve was started in).
func TestProjectCatalogRefusesAProjectNobodyListed(t *testing.T) {
	f, env, other := hqFixture(t)
	read := newActivityRead(env)
	if _, err := read.ProjectCatalog(projectPath(other)); err != nil {
		t.Fatalf("a listed project was refused: %v", err)
	}
	if _, err := read.ProjectCatalog(projectPath(filepath.Join(f.proj, "..", "stranger"))); err == nil {
		t.Error("a project nobody listed was accepted")
	}
}

// TestLaunchOptionsOffersTheLastWorkspaceThenTheFreeOnes: the start sheet's order
// is the last workspace, a free one, then the busy ones which cannot be chosen
// (spec 5 章).
func TestLaunchOptionsOffersTheLastWorkspaceThenTheFreeOnes(t *testing.T) {
	_, env, _ := hqFixture(t)
	read := newActivityRead(env)
	read.now = func() time.Time { return activityNow }

	options, err := read.LaunchOptions(domainplace.Input(env.ProjectRoot.String()), "core", "project")
	if err != nil {
		t.Fatal(err)
	}
	if options.LastWorkspace == nil || options.LastWorkspace.ID != hqProjectSession {
		t.Errorf("last workspace = %+v, want w1", options.LastWorkspace)
	}
	if len(options.Workspaces) != 3 {
		t.Fatalf("workspaces = %+v", options.Workspaces)
	}
	if options.Workspaces[0].ID != hqProjectSession || options.Workspaces[0].Why != "last" || !options.Workspaces[0].Selectable {
		t.Errorf("the first workspace = %+v, want the last one", options.Workspaces[0])
	}
	busy := options.Workspaces[len(options.Workspaces)-1]
	if busy.Selectable || busy.Instance == "" {
		t.Errorf("the busy workspace = %+v, want it last and not selectable", busy)
	}
	if options.SuggestedName != "core-"+filepath.Base(env.ProjectRoot.String()) {
		t.Errorf("suggested name = %q", options.SuggestedName)
	}
	if len(options.Clash) != 1 || options.Clash[0].Instance != "core" {
		t.Errorf("clash = %+v, want the running core", options.Clash)
	}
}

// TestLaunchOptionsCarriesTheDescription: the start sheet is one of the places a
// person picks a template, so it reads the template's description (d-5f55).
// A global template carries it before a project is picked, too.
func TestLaunchOptionsCarriesTheDescription(t *testing.T) {
	f, env, _ := hqFixture(t)
	read := newActivityRead(env)
	read.now = func() time.Time { return activityNow }

	writeFile(t, filepath.Join(f.proj, ".hergy", "teams", "core", "team.yaml"),
		"version: 1\ndescription: 注文の流れを作り直す\nmembers:\n  - name: lead\n    role: lead\n    profile: coder\nturns:\n  - human -> lead\n  - lead -> human\n")
	options, err := read.LaunchOptions(domainplace.Input(env.ProjectRoot.String()), "core", "project")
	if err != nil {
		t.Fatal(err)
	}
	if options.Description != "注文の流れを作り直す" {
		t.Errorf("the project start's description = %q", options.Description)
	}

	writeFile(t, filepath.Join(env.GlobalDir, "teams", "world", "team.yaml"),
		"version: 1\ndescription: どのプロジェクトでも使う相談\nmembers:\n  - name: lead\n    role: lead\n    profile: coder\nturns:\n  - human -> lead\n  - lead -> human\n")
	options, err = read.LaunchOptions("", "world", "global")
	if err != nil {
		t.Fatal(err)
	}
	if options.Description != "どのプロジェクトでも使う相談" {
		t.Errorf("the global start's description = %q", options.Description)
	}
}

// catGlobalDefs is how many team templates the global layer holds, for a test
// that does not want to write the number down.
func catGlobalTemplates(t *testing.T, env environment.Env) []string {
	t.Helper()
	dir := filepath.Join(env.GlobalDir, "teams")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	out := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			out = append(out, entry.Name())
		}
	}
	return out
}

// copyTree lays one tree over another, for a test that needs a second project.
func copyTree(from, to string) error {
	return filepath.WalkDir(from, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(from, path)
		if err != nil {
			return err
		}
		target := filepath.Join(to, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, raw, 0o644)
	})
}

// TestStartLaunchRefusesANameThatIsRunning: a start whose name a running team
// already uses is refused with the name hergy suggests (hergy up --as).
func TestStartLaunchRefusesANameThatIsRunning(t *testing.T) {
	_, env, _ := hqFixture(t)
	read := newActivityRead(env)
	read.now = func() time.Time { return activityNow }

	_, err := read.StartLaunch(display.HQLaunchIn{
		Project: domainplace.Input(env.ProjectRoot.String()), Template: "core", Place: "project",
		Workspace: display.HQWorkspaceIn{ID: hqProjectSession},
	})
	if err == nil {
		t.Fatal("a taken name was accepted")
	}
	if !strings.Contains(err.Error(), "core") {
		t.Errorf("the refusal does not name the team: %v", err)
	}
}

// TestStartLaunchRefusesABusyWorkspace: one workspace holds one team (d-73fc).
func TestStartLaunchRefusesABusyWorkspace(t *testing.T) {
	_, env, _ := hqFixture(t)
	read := newActivityRead(env)
	read.now = func() time.Time { return activityNow }

	_, err := read.StartLaunch(display.HQLaunchIn{
		Project: domainplace.Input(env.ProjectRoot.String()), Template: "core", Place: "project", Name: "core-second",
		Workspace: display.HQWorkspaceIn{ID: hqScratchSession},
	})
	if err == nil {
		t.Fatal("a busy workspace was accepted")
	}
	if !strings.Contains(err.Error(), "core") {
		t.Errorf("the refusal does not name the team in the workspace: %v", err)
	}
}

// TestGlobalOptionsSaysWhichProjectsCanTakeTheTemplate: a project that defines
// the same name itself cannot start the global one (spec 5 章).
func TestGlobalOptionsSaysWhichProjectsCanTakeTheTemplate(t *testing.T) {
	_, env, other := hqFixture(t)
	read := newActivityRead(env)
	read.now = func() time.Time { return activityNow }

	options, err := read.LaunchOptions("", "core", "global")
	if err != nil {
		t.Fatal(err)
	}
	if len(options.Projects) != 2 {
		t.Fatalf("projects = %+v", options.Projects)
	}
	for _, one := range options.Projects {
		want := one.Path.String() == other
		if one.Available != want {
			t.Errorf("%s available = %v, want %v", one.Path, one.Available, want)
		}
	}
}

// TestStartLaunchRefusesAGlobalTemplateInAShadowingProject: the project's own
// same-named template is the one hergy would use, so the start is refused
// rather than silently starting another team (spec 5 章).
func TestStartLaunchRefusesAGlobalTemplateInAShadowingProject(t *testing.T) {
	_, env, _ := hqFixture(t)
	read := newActivityRead(env)
	read.now = func() time.Time { return activityNow }

	_, err := read.StartLaunch(display.HQLaunchIn{
		Project: domainplace.Input(env.ProjectRoot.String()), Template: "core", Place: "global",
		Workspace: display.HQWorkspaceIn{ID: hqProjectSession},
	})
	if err == nil {
		t.Fatal("a global template shadowed by the project was accepted")
	}
	if !strings.Contains(err.Error(), "core") {
		t.Errorf("the refusal does not name the template: %v", err)
	}
}

// TestALaunchSaysWhereAStartupQuestionWaits: the progress an API caller reads
// names the member, the place and the command while a member asks a question at
// startup, and goes back to starting when the answer is in (d-d589).
func TestALaunchSaysWhereAStartupQuestionWaits(t *testing.T) {
	var launches hqprogress.Store
	op := launches.Start(hqprogress.Launch{
		Instance: "core", Template: "core", Project: projectPath("/p"), ProjectName: "p",
		Phase: "starting", Steps: []hqprogress.Step{},
	}, nil, nil, "")
	display.ObserveLaunch(op, display.Progress{Stage: "起動しています"})
	display.ObserveLaunch(op, display.Progress{
		Stage: "待っています",
		Waiting: &display.Waiting{
			Member: "lead", Agent: "core-lead", Workspace: "p-dev", Tab: "core", Pane: "core-lead",
		},
	})
	state := op.Snapshot()
	if state.Phase != "awaiting" || state.Waiting == nil {
		t.Fatalf("the launch = %+v, want awaiting with a waiting member", state)
	}
	if state.Waiting.Agent != "core-lead" || state.Waiting.Pane != "core-lead" || state.Waiting.Command != "hergy up core" {
		t.Errorf("waiting = %+v", state.Waiting)
	}
	display.ObserveLaunch(op, display.Progress{State: progress.StartupPromptReceived, Member: "lead"})
	display.ObserveLaunch(op, display.Progress{Stage: "送っています"})
	display.ObserveLaunch(op, display.Progress{Waiting: nil})
	state = op.Snapshot()
	if state.Phase != "starting" || state.Waiting != nil {
		t.Errorf("after the answer the launch = %+v, want starting", state)
	}
	op.Finish("done", "", display.LaunchDoneText)
	if state = op.Snapshot(); state.Phase != "done" {
		t.Errorf("the finished launch = %+v", state)
	}
}

// TestAScreenPathSaysWhatToWrite: a path typed in a screen gets the words a
// screen writes, not the ones a person reading config.yaml gets (audit B3).
func TestAScreenPathSaysWhatToWrite(t *testing.T) {
	f := newFixture(t)
	env, err := environment.NewEnv(agentcli.ProfileRules{})
	if err != nil {
		t.Fatal(err)
	}
	read := newActivityRead(env)
	initLocales(t)
	if _, err := read.AddProject("rel/x", -1); err == nil {
		t.Fatal("a relative path was accepted")
	} else if want := i18n.Tf("web.hq.path_relative", "rel/x"); !strings.Contains(err.Error(), want) {
		t.Errorf("the refusal = %v, want %q", err, want)
	}
	if _, err := read.AddProject("  ", -1); err == nil {
		t.Fatal("an empty path was accepted")
	} else if want := i18n.T("web.hq.path_empty"); !strings.Contains(err.Error(), want) {
		t.Errorf("the refusal = %v, want %q", err, want)
	}
	_ = f
}

// TestServeNamesTheConfigFileOnABrokenProjectPath: a project path serve cannot
// read is a setting of config.yaml, and the sentence names that file, as validate
// does (audit B3).
func TestServeNamesTheConfigFileOnABrokenProjectPath(t *testing.T) {
	f := newFixture(t)
	writeFile(t, filepath.Join(f.cfg, "hergy", "config.yaml"), "version: 1\nprojects:\n  - rel/x\n")
	_, stderr, code := run("serve", "--no-open", "--port", "0")
	if code == 0 {
		t.Fatal("serve with a relative project path started")
	}
	path := filepath.Join(f.cfg, "hergy", "config.yaml")
	if !strings.Contains(stderr, path) || !strings.Contains(stderr, "rel/x") {
		t.Errorf("the refusal does not name the file and the entry:\n%s", stderr)
	}
}

// teamNamed is one team of a running reading, by name.
func teamNamed(running display.HQRunning, name string) display.HQRunningInstance {
	for _, one := range running.Instances {
		if one.Instance.String() == name {
			return one
		}
	}
	return display.HQRunningInstance{}
}

// TestRunningNamesTheMembersNoAgentIsLiveFor: GET /api/hq/running names, for each
// running team, the members its template has that no agent is live for: the
// ones hergy apply starts (r-5d1a, d-36ef).
func TestRunningNamesTheMembersNoAgentIsLiveFor(t *testing.T) {
	_, env, _ := hqFixture(t)
	read := newActivityRead(env)
	read.now = func() time.Time { return activityNow }

	core := teamNamed(read.Running(t.Context()), "core")
	if len(core.Members) != 2 {
		t.Fatalf("core's members = %+v, want the template's two", core.Members)
	}
	if !slices.Equal(core.NotUp, []string{"builder"}) {
		t.Fatalf("core's not_up = %v, want only builder (the lead is live)", core.NotUp)
	}
}

// TestAProjectListedByASubdirectoryIsTheRepository: a projects: entry that is a
// directory inside a git repository names that repository's project, and the
// screens ask for the root the headquarters shows. The read is not refused for
// the project it lists (r-1db7 L1).
func TestAProjectListedByASubdirectoryIsTheRepository(t *testing.T) {
	f := newFixture(t)
	mustRun(t, "new", "demo")
	sub := filepath.Join(f.proj, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(f.cfg, "hergy", "config.yaml"), "version: 1\nprojects:\n  - "+sub+"\n")
	read := newActivityRead(serveEnv(t))

	projects, err := read.Projects(t.Context())
	if err != nil {
		t.Fatalf("Projects: %v", err)
	}
	var listed display.HQProject
	for _, one := range projects.Projects {
		if one.Listed {
			listed = one
		}
	}
	if listed.Path.String() == "" {
		t.Fatalf("no project is listed: %+v", projects.Projects)
	}
	if listed.Path.Compare(projectPath(f.proj)) != domainplace.Same {
		t.Fatalf("the listed project = %q, want the repository root %q", listed.Path, f.proj)
	}
	if _, err := read.ProjectCatalog(listed.Path); err != nil {
		t.Errorf("the screen's read of the listed project was refused: %v", err)
	}
}

func newActivityRead(env environment.Env) *Reader {
	return newActivityReadWith(env, source.Disk{}, &hqprogress.Store{})
}
