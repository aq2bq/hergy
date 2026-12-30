package app

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/display"
	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/selection"
	"github.com/aq2bq/hergy/internal/staffing"
	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"

	"github.com/aq2bq/hergy/internal/app/teststate"
	"github.com/aq2bq/hergy/internal/domain/agentkind"
	turnfile "github.com/aq2bq/hergy/internal/turntaking/statefile"
)

func TestRexActivityKeepsProjectScopeAndOrdersWaitingFirst(t *testing.T) {
	f, env, _ := hqFixture(t)
	r := newActivityRead(env)
	r.now = fixedOpsTime
	list := r.List(t.Context())
	if !list.Rex.OK || list.Running != 2 || list.Waiting != 1 || len(list.Items) != 2 ||
		list.Items[0].Name != "core" || list.Items[1].Name != "ledger" {
		t.Fatalf("activity across listed projects = %+v", list)
	}
	out, stderr, code := run("status")
	if code != 0 || !strings.Contains(out, "core") || !strings.Contains(out, "ledger") {
		t.Fatalf("status across listed projects = %d %s\n%s", code, out, stderr)
	}
	if err := os.Remove(filepath.Join(f.cfg, "hergy", "config.yaml")); err != nil {
		t.Fatal(err)
	}
	r = newActivityRead(serveEnv(t))
	r.now = fixedOpsTime
	list = r.List(t.Context())
	if !list.Rex.OK || list.Running != 1 || len(list.Items) != 1 || list.Items[0].Name != "core" {
		t.Fatalf("activity in current project = %+v", list)
	}
}

func TestRexNamedStatusUsesRegisteredProject(t *testing.T) {
	_, env, other := hqFixture(t)
	input := MemberInput{Env: env, Instance: selection.Unresolved("ledger")}
	rows, err := Status(t.Context(), StatusInput{MemberInput: input})
	if err != nil || len(rows) != 1 || rows[0].Instance.Project.Compare(projectPath(other)) != place.Same {
		t.Fatalf("named status across projects = %+v, %v; want project %s", rows, err, other)
	}
}

func TestRexActivityBoardKeepsPermissionAheadOfAnOlderHandoff(t *testing.T) {
	fixture, env, _ := hqFixture(t)
	turns := filepath.Join(fixture.state, "hergy")
	ledger := teamState(t, "ledger")
	watcher, err := turnfile.HoldWatcher(turns, ledger.Name())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = watcher.Close() }()
	if err := turnfile.WriteLegacy(turnfile.Path(turns, "ledger"), &turnfile.LegacyState{
		Instance: "ledger", Holder: "human", From: "lead", Since: fixedOpsTime().Add(-time.Hour),
	}); err != nil {
		t.Fatal(err)
	}
	reader := newActivityRead(env)
	reader.now = fixedOpsTime
	list := reader.List(t.Context())
	if len(list.Items) != 2 ||
		list.Items[0].Name != "ledger" || list.Items[0].Summary.BoardRank != 1 ||
		list.Items[1].Name != "core" || list.Items[1].Summary.BoardRank != 0 {
		t.Fatalf("activity list = %+v", list)
	}
}

func TestRexActivityKeepsConnectionErrorsVisible(t *testing.T) {
	f := newFixture(t)
	socket := filepath.Join(f.cfg, "missing.sock")
	t.Setenv("REX_SERVER", "unix://"+socket)
	r := newActivityRead(serveEnv(t))
	r.now = fixedOpsTime
	list := r.List(t.Context())
	if list.Rex.OK || list.Rex.Text == "" || len(list.Items) != 0 || strings.Contains(list.Rex.Text, socket) {
		t.Fatalf("activity connection error = %+v", list)
	}
	out, stderr, code := run("status")
	if code == 0 || !strings.Contains(stderr, "Rex") {
		t.Fatalf("status connection error = %d %s\n%s", code, out, stderr)
	}
}

func TestRexRenameLooksOutsideTheProjectList(t *testing.T) {
	f, _, other := hqFixture(t)
	if err := os.Remove(filepath.Join(f.cfg, "hergy", "config.yaml")); err != nil {
		t.Fatal(err)
	}
	r := newActivityRead(serveEnv(t))
	r.now = fixedOpsTime
	path := projectPath(filepath.Join(other, ".hergy", "teams", "ledger", "team.yaml"))
	err := r.CheckTemplateRename(path)
	refusal, ok := errors.AsType[*display.HQError](err)
	if !ok || refusal.Status != http.StatusConflict || !strings.Contains(refusal.Error(), "ledger") {
		t.Fatalf("rename used project filtering: %v", err)
	}
	unrelated := projectPath(filepath.Join(f.proj, ".hergy", "teams", "unknown", "team.yaml"))
	if err := r.CheckTemplateRename(unrelated); err != nil {
		t.Fatalf("rename refused a template without a live run: %v", err)
	}
}

func TestRexApplyReportsWorkerProfileDriftWithoutRestartingTheMember(t *testing.T) {
	f := newFixture(t)
	workersProject(t, f)
	if err := os.Rename(filepath.Join(f.proj, ".hergy", "teams", "dev"), filepath.Join(f.proj, ".hergy", "teams", "demo")); err != nil {
		t.Fatal(err)
	}
	root := teststate.RexLaunch(t)
	env := serveEnv(t)
	startRexTestTeamWithLegacyReceipts(t, env)
	path := filepath.Join(f.proj, ".hergy", "teams", "demo", "team.yaml")
	body := readFile(t, path)
	writeFile(t, path, strings.Replace(body, "purpose: 調査\n    profile: seeker", "purpose: 調査\n    profile: developer", 1))
	r := newActivityRead(env)
	r.now = fixedOpsTime
	list := r.Apply(t.Context())
	if !list.Rex.OK || len(list.Instances) != 1 || len(list.Instances[0].Notes) != 1 ||
		!strings.Contains(list.Instances[0].Notes[0], "調査") || len(list.Instances[0].Members) != 1 {
		t.Fatalf("worker drift = %+v", list)
	}
	lead := list.Instances[0].Members[0]
	if lead.How != staffing.Reprompt || lead.ConversationLost {
		t.Fatalf("worker profile changed the member process: %+v", lead)
	}
	changed := false
	for _, change := range lead.Changes {
		if change.Kind == "worker" {
			t.Fatalf("profile change reported a new worker: %+v", change)
		}
		changed = changed || change.Kind == "worker_profile"
	}
	if !changed {
		t.Fatalf("worker change missing from %+v", lead.Changes)
	}
	raw := mustRun(t, "apply", "--dry", "--json")
	var report struct {
		Teams []struct {
			Notes []string `json:"Notes"`
		} `json:"Teams"`
	}
	if err := json.Unmarshal([]byte(raw), &report); err != nil || len(report.Teams) != 1 ||
		len(report.Teams[0].Notes) != 1 || !strings.Contains(report.Teams[0].Notes[0], "調査") {
		t.Fatalf("apply JSON worker note = %s, %v", raw, err)
	}
	writeFile(t, filepath.Join(root, testDemoRexBlockID(t, "demo-lead")+".status"), teststate.LaunchStatus("working"))
	if out, stderr, code := run("apply", "--dry"); code != 1 || stderr == "" || !strings.Contains(out, "調査") {
		t.Fatalf("dry apply left worker-profile note behind: %d %s\n%s", code, out, stderr)
	}

}

func TestRexReadyApplyDryHasNoChangesAndReportsBrokenTemplates(t *testing.T) {
	f := newFixture(t)
	mustRun(t, "new", "demo")
	teststate.RexLaunch(t)
	startRexTestTeam(t, serveEnv(t), "demo")
	if out := mustRun(t, "apply", "--dry"); !strings.Contains(out, "no change to apply") {
		t.Fatalf("empty dry plan = %q", out)
	}
	if err := os.Remove(filepath.Join(f.proj, ".hergy", "teams", "demo", "team.yaml")); err != nil {
		t.Fatal(err)
	}
	out, stderr, code := run("apply", "--dry")
	if code != 1 || !strings.Contains(out, "demo") || stderr == "" {
		t.Fatalf("broken template dry plan = %d %s\n%s", code, out, stderr)
	}
}

func TestWorkerReadersKeepOnlyThisRunsFacts(t *testing.T) {
	f := newFixture(t)
	team := fixtureDemoTeam()
	at := activityNow
	for _, from := range []string{"a", "b"} {
		if err := teststate.Write(teststate.Instance{Name: "demo", Template: "demo", Project: f.proj, StartedAt: at}); err != nil {
			t.Fatal(err)
		}
		if hirers := hireSources(teamState(t, "demo")); len(hirers) != 0 {
			t.Fatalf("new run inherited a hirer: %v", hirers)
		}
		if _, ok := staffingfile.WorkerHiredAt(projectPath(f.proj), "demo", "demo-helper"); ok {
			t.Fatal("new run inherited a hire time")
		}
		hired := at.Add(time.Minute)
		if err := teststate.Hire("demo", teststate.Worker{Name: "demo-helper", From: from, Tab: "worker:demo/helper", Time: hired}); err != nil {
			t.Fatal(err)
		}
		current := teamState(t, "demo")
		if got := hireSources(current)["demo-helper"]; got != from {
			t.Fatalf("current worker's hirer = %q, want %q", got, from)
		}
		store, err := staffingfile.Open()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := store.NewRexAttempt(team, current.Generation(), "demo-helper", agentkind.FromProfile("codex")); err != nil {
			t.Fatal(err)
		}
		roster := teamState(t, "demo").Staffing().Participations()
		if !slices.ContainsFunc(roster, func(row staffing.Participation) bool {
			return row.Label == "helper" && row.Member.Hire.At.Equal(hired)
		}) {
			t.Fatalf("current worker missing from Turn-taking roster: %+v", roster)
		}
		if got, ok := staffingfile.InstanceStartedAt(projectPath(f.proj), "demo"); !ok || !got.Equal(at) {
			t.Fatalf("start = %s, %t", got, ok)
		}
		if got, ok := staffingfile.WorkerHiredAt(projectPath(f.proj), "demo", "demo-helper"); !ok || !got.Equal(hired) {
			t.Fatalf("hire = %s, %t", got, ok)
		}
		if _, ok := staffingfile.WorkerHiredAt(projectPath(t.TempDir()), "demo", "demo-helper"); ok {
			t.Fatal("another project borrowed the hire time")
		}
		if err := store.End(team); err != nil {
			t.Fatal(err)
		}
		at = at.Add(time.Hour)
	}
}

func TestActivityBadgeAndTurnLineUseOneStateReading(t *testing.T) {
	f := newActivityFixture(t)
	activityRex(t, f)
	r := newActivityRead(serveEnv(t))
	r.now = fixedOpsTime
	read := r.readActivityAt(t.Context())
	teams := r.teamsOf(read)
	if len(teams) != 1 {
		t.Fatalf("found %d active teams", len(teams))
	}
	judged := judgeRead(teams[0], read, activityNow)
	path := turnfile.Path(filepath.Join(f.state, "hergy"), "rex-core")
	if err := turnfile.WriteLegacy(path, &turnfile.LegacyState{Instance: "rex-core", Holder: "lead", From: "human", Since: activityNow}); err != nil {
		t.Fatal(err)
	}
	item := display.ActivityItemOf(display.ActivityRow{Instance: judged.Instance, Turn: judged.turn})
	if item.Summary.State != "handed" || item.Summary.Turn == nil || item.Summary.Turn.Holder != "human" {
		t.Fatalf("badge and turn diverged after the source changed: %+v", item.Summary)
	}
}

func TestDownRefusesAWorkerNameTwoTeamsHave(t *testing.T) {
	a, b := fixtureSeen("alpha"), fixtureSeen("beta")
	input := downInput("helper")
	workers := []staffing.DownWorkerName{
		{Instance: a, Short: fixtureSeen("helper"), Agent: fixtureSeen("alpha-helper"), Label: fixtureSeen("worker:alpha/helper")},
		{Instance: b, Short: fixtureSeen("helper"), Agent: fixtureSeen("beta-helper"), Label: fixtureSeen("worker:beta/helper")},
	}
	teams := []name.Seen{a, b}
	choice := staffing.DownRequest(input.String()).Select(teams, workers)
	if err := staffingrex.DownSelectionError(input.String(), teams, choice); err == nil ||
		!strings.Contains(err.Error(), "alpha-helper") || !strings.Contains(err.Error(), "beta-helper") {
		t.Fatalf("ambiguous worker = %v", err)
	}
	selected := staffing.DownRequest(downInput("beta-helper").String()).Select(teams, workers)
	err := staffingrex.DownSelectionError("beta-helper", teams, selected)
	if err != nil || len(selected.Workers) != 1 || selected.Workers[0] != workers[1] {
		t.Fatalf("qualified worker = %+v, %v", selected, err)
	}
}

func TestRexCLIStatusKeepsEnglishLabelsAndExplainsLiveStates(t *testing.T) {
	f := newFixture(t)
	mustRun(t, "new", "demo")
	root := teststate.RexLaunch(t)
	startRexTestTeam(t, serveEnv(t), "demo")
	for _, c := range []struct {
		lead, builder, lang, judgement string
	}{
		{"working", "blocked", "ja", "waiting for permission"},
		{"idle", "idle", "en", "stalled"},
		{"working", "idle", "en", "working"},
	} {
		t.Run(c.judgement, func(t *testing.T) {
			writeFile(t, filepath.Join(root, testDemoRexBlockID(t, "demo-lead")+".status"), teststate.LaunchStatus(c.lead))
			writeFile(t, filepath.Join(root, testDemoRexBlockID(t, "demo-builder")+".status"), teststate.LaunchStatus(c.builder))
			out := mustRun(t, "status", "demo", "--lang", c.lang)
			for _, want := range []string{"team instance: demo\n", "demo-lead: " + c.lead, "demo-builder: " + c.builder, "\n" + c.judgement + "\n"} {
				if !strings.Contains(out, want) {
					t.Errorf("status omitted %q:\n%s", want, out)
				}
			}
		})
	}
	builder, ok := teamState(t, "demo").RexAttempt("demo-builder")
	if !ok {
		t.Fatal("builder has no attempt")
	}
	if err := os.Remove(filepath.Join(root, builder.BlockID)); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(root, testDemoRexBlockID(t, "demo-lead")+".status"), teststate.LaunchStatus("idle"))
	if out := mustRun(t, "status", "demo"); !strings.Contains(out, "demo-builder: not running") ||
		!strings.Contains(out, "\nstalled\n") {
		t.Fatalf("status of absent builder = %s", out)
	}

	writeFile(t, filepath.Join(f.proj, ".hergy", "teams", "demo", "team.yaml"), "[broken")
	if out := mustRun(t, "status"); !strings.Contains(out, "team.yaml") || !strings.Contains(out, "demo") {
		t.Fatalf("status lost the broken template: %s", out)
	}
	if err := os.Remove(filepath.Join(f.proj, ".hergy", "teams", "demo", "team.yaml")); err != nil {
		t.Fatal(err)
	}
	if out := mustRun(t, "status"); !strings.Contains(out, i18n.T("status.template_elsewhere")) {
		t.Fatalf("status lost the missing template: %s", out)
	}

}

func TestRexProjectAliasReadsTheSameRun(t *testing.T) {
	f := newFixture(t)
	mustRun(t, "new", "demo")
	teststate.RexLaunch(t)
	env := serveEnv(t)
	startRexTestTeam(t, env, "demo-hotfix")
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(f.proj, alias); err != nil {
		t.Fatal(err)
	}
	if out := mustRun(t, "status", "-C", alias); !strings.Contains(out, "demo-hotfix") || strings.Contains(out, "not found") {
		t.Fatalf("alias status = %s", out)
	}
	if out := mustRun(t, "apply", "--dry", "--team", "demo-hotfix", "-C", alias); !strings.Contains(out, "no change to apply") {
		t.Fatalf("alias apply = %s", out)
	}
	r := newActivityRead(env)
	r.now = fixedOpsTime
	runs, err := r.PromptRuns(projectPath(alias), "demo", "project")
	if err != nil || len(runs) != 1 || runs[0].Instance.String() != "demo-hotfix" || runs[0].Project != env.ProjectRoot {
		t.Fatalf("alias prompt runs = %+v, %v", runs, err)
	}
	history, err := r.PromptHistory(projectPath(alias), "demo", "project", "lead", "demo-hotfix")
	if err != nil || history.Status != "recorded" || history.Recorded == nil ||
		!strings.Contains(history.Recorded.Text, "demo-hotfix-lead") {
		t.Fatalf("alias prompt history = %+v, %v", history, err)
	}
}

func TestRexEmptySessionStatusAndDown(t *testing.T) {
	newFixture(t)
	teststate.RexLaunch(t)
	if out := mustRun(t, "status"); !strings.Contains(out, "no team instances are running") {
		t.Fatalf("status of empty session = %q", out)
	}
	out, stderr, code := run("down", "demo", "--dry")
	if code == 0 || out != "" || !strings.Contains(stderr, "demo") {
		t.Fatalf("down in empty session = %d %s\n%s", code, out, stderr)
	}
}

func TestRexActivityDetailReadsOnlyTheNeededScreenAndKeepsWorkerProvenance(t *testing.T) {
	f := newFixture(t)
	receiptTeam(t, f)
	root := teststate.RexLaunch(t)
	env := serveEnv(t)
	startRexTestTeam(t, env, "demo")
	in := MemberInput{Env: env, Instance: opsTeam(t, "demo"), Timeout: 2000, Now: fixedOpsTime}
	if _, err := Hire(t.Context(), HireInput{MemberInput: in, Name: "helper", From: "a", Purpose: "research", Task: "Inspect the outline."}); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(f.proj, "gy.toml"), "[scopes.product]\n")
	gyTrace := filepath.Join(root, "gy-called")
	t.Setenv("HERGY_TEST_GY_TRACE", gyTrace)
	fakeGy := filepath.Join(root, "gy")
	if err := os.WriteFile(fakeGy, []byte("#!/bin/sh\nprintf 'called\\n' > \"$HERGY_TEST_GY_TRACE\"\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HERGY_GY", fakeGy)
	block := testDemoRexBlockID(t, "demo-a")
	writeFile(t, filepath.Join(root, block+".status"), `{"records":[{"app":"claude-code","state":"blocked","title":"Inspecting an outline","owner":{"pid":31,"name":"claude"}}]}`)
	const prompt = "Bash command\n  git status\nDo you want to proceed?\n1. Yes\n3. No"
	screen := filepath.Join(root, block+".screen")
	writeFile(t, screen, "older terminal output\n"+prompt+"\n")
	r := newActivityRead(env)
	r.now = fixedOpsTime
	trace := filepath.Join(root, "calls")
	before := readFile(t, trace)
	list := r.List(t.Context())
	if !list.Rex.OK || list.Running != 1 || list.Waiting != 1 || readFile(t, trace) != before {
		t.Fatalf("activity list read the terminal screen or lost the waiting member: %+v", list)
	}
	if _, err := os.Stat(gyTrace); !os.IsNotExist(err) {
		t.Fatalf("activity called gy: %v", err)
	}
	doc, ok := r.One(t.Context(), "demo")
	if !ok || doc.Question != prompt || len(doc.Nodes) != 3 || len(doc.Hired) != 1 ||
		doc.Hired[0].Name != "helper" || doc.Hired[0].From != "a" || doc.Nodes[0].Doing != "Inspecting an outline" ||
		doc.Nodes[0].Question != prompt {
		t.Fatalf("activity detail = %+v", doc)
	}
	if len(doc.ReplyTargets) != 1 || doc.ReplyTargets[0].Pane != block ||
		doc.ReplyTargets[0].Agent != "demo-a" || doc.ReplyTargets[0].Kind != "permission" ||
		doc.ReplyTargets[0].Question != prompt {
		t.Fatalf("activity reply target = %+v", doc.ReplyTargets)
	}
	if got := strings.TrimPrefix(readFile(t, trace), before); got != "capture demo-a\n" {
		t.Fatalf("activity detail requested the screen %q", got)
	}
	if err := os.Remove(screen); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(screen, 0700); err != nil {
		t.Fatal(err)
	}
	doc, ok = r.One(t.Context(), "demo")
	if !ok || doc.Question != i18n.T("web.activity.question_unread") {
		t.Fatalf("unreadable question = %+v", doc)
	}
	writeFile(t, filepath.Join(root, testDemoRexBlockID(t, "demo-a")+".status"), teststate.LaunchStatus("working"))
	before = readFile(t, trace)
	doc, ok = r.One(t.Context(), "demo")
	if !ok || doc.Question != "" || len(doc.Nodes) != 3 || readFile(t, trace) != before {
		t.Fatalf("activity read screen for a working team: %+v", doc)
	}
}

func TestRunningTeamReadsItsRegisteredProjectTemplate(t *testing.T) {
	f := newFixture(t)
	mustRun(t, "new", "demo")
	other := t.TempDir()
	if err := copyTree(filepath.Join(f.proj, ".hergy"), filepath.Join(other, ".hergy")); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(other, ".hergy", "teams", "demo", "team.yaml")
	writeFile(t, path, strings.Replace(readFile(t, path), "description: ", "description: Other project. ", 1))
	if err := teststate.Write(teststate.Instance{Name: "demo-live", Template: "demo", Project: other}); err != nil {
		t.Fatal(err)
	}
	state := teamState(t, "demo-live")
	run := staffingrex.Running{Instance: state.Name().Ref(), Template: "demo", Project: state.Launch().Project, State: state}
	got := readRunningInstances(serveEnv(t), session{Runs: []staffingrex.Running{run}})
	if len(got) != 1 || got[0].Built == nil || got[0].Project.Compare(projectPath(other)) != place.Same ||
		!strings.HasPrefix(got[0].Built.Instance.Template.Description, "Other project.") {
		t.Fatalf("run picked the wrong project template: %+v", got)
	}
}
