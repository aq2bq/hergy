package app

import (
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/display"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/rexclient/rexid"
	"github.com/aq2bq/hergy/internal/settings"
	"github.com/aq2bq/hergy/internal/settings/resource"
	"github.com/aq2bq/hergy/internal/source"
	"github.com/aq2bq/hergy/internal/staffing"
	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter/launcher"
	"github.com/aq2bq/hergy/internal/staffing/startrequest"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
)

func openFigure(t *testing.T, name string) RunTopology {
	t.Helper()
	env := serveEnv(t)
	cat := env.Catalog(source.Disk{})
	ref, err := resource.NewRef(domainplace.Template, domainplace.In(env.ProjectRoot), "demo")
	if err != nil {
		t.Fatal(err)
	}
	runs := []display.PromptRun{{Instance: fixtureRunningTeam(name), Project: env.ProjectRoot}}
	r, bad := OpenTopology(resource.Scope{Catalog: cat}, ref, name, runs)
	if bad != nil {
		t.Fatal(bad)
	}
	return r
}

func seedTopologyRun(t *testing.T, name string) {
	t.Helper()
	env := serveEnv(t)
	r, err := resolveStart(StartInput{Env: env, Request: startrequest.Request{Template: fixtureTemplateName(), Name: name}})
	if err != nil {
		t.Fatal(err)
	}
	store, err := staffingfile.Open()
	if err != nil {
		t.Fatal(err)
	}
	r.generation, err = store.Begin(r.ModelInstanceName(), launchFacts(env, r, staffingfile.Workspace{ID: testRexSession}, nil))
	if err != nil {
		t.Fatal(err)
	}
	if err := seedTopologyReceipts(r, "up", false); err != nil {
		t.Fatal(err)
	}
}

func seedTopologyReceipts(r *Resolved, command string, resend bool) error {
	store, err := staffingfile.Open()
	if err != nil {
		return err
	}
	receipts := make([]staffingfile.Receipt, 0, len(r.Starts))
	for _, member := range r.Starts {
		receipt := staffingfile.Receipt{Name: member.Name.String(), Short: member.Short.String(), Prompt: member.Prompt,
			Command: command, Time: time.Now(), Executable: executable(), Lang: i18n.HandedLanguage(),
			Start: staffingfile.StartFingerprint(member.Kind.String(), member.Args), Env: staffingfile.EnvFingerprint(member.Env),
			TurnDestinations: append([]string{}, member.Turns...)}
		for _, doc := range member.Documents {
			receipt.Docs = append(receipt.Docs, staffingfile.Doc{Path: doc.Doc.Path, Layer: doc.Doc.Layer, Text: doc.Text})
		}
		receipts = append(receipts, receipt)
	}
	if resend {
		return store.Resend(r.ModelInstanceName(), r.generation, receipts)
	}
	return store.Receive(r.ModelInstanceName(), r.generation, receipts)
}

func placeTopologyPanes(t *testing.T, name string, firstBlock int) {
	t.Helper()
	run := teamState(t, name)
	store, err := staffingfile.Open()
	if err != nil {
		t.Fatal(err)
	}
	window, _ := rexid.ParseWindow(fmt.Sprintf("window:01a27827-3a33-7c5c-b1d2-%012x", firstBlock))
	for i, member := range readTopologyTeam(t, name).Starts {
		attempt, err := store.NewRexAttempt(run.Name(), run.Generation(), member.Name.String(), member.Kind)
		if err != nil {
			t.Fatal(err)
		}
		block, err := rexid.ParseBlock(fmt.Sprintf("block:01a27827-3a33-7c5c-b1d2-%012x", firstBlock+i))
		if err != nil {
			t.Fatal(err)
		}
		if err := store.PlaceRexAttempt(run.Name(), run.Generation(), attempt, window, block); err != nil {
			t.Fatal(err)
		}
	}
}

func readTopologyTeam(t *testing.T, name string) *Resolved {
	t.Helper()
	env := serveEnv(t)
	state := teamState(t, name)
	r, err := buildRunning(env.Catalog(source.Disk{}), env.ProjectRoot, staffingrex.Running{Instance: state.Name().Ref(), State: state})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func topologyDelivery(t *testing.T, names ...string) ApplyList {
	t.Helper()
	read := session{ByInstance: map[string]session{}}
	for _, name := range names {
		run := teamState(t, name)
		read.Runs = append(read.Runs, staffingrex.Running{Instance: run.Name().Ref(), Template: run.Launch().Template.String(), Project: run.Launch().Project, State: run})
		var tab staffingrex.InstanceTab
		tab.Label, tab.WorkspaceID = run.Name().Observation(), testRexSession
		var agents []staffingrex.Agent
		for _, invocation := range run.Staffing().Invocations() {
			agent := fixtureSeen(invocation.Label)
			tab.ID = invocation.Window
			tab.Agents = append(tab.Agents, agent)
			agents = append(agents, staffingrex.Agent{
				Name: agent, Status: "idle", PaneID: domainname.PaneID(invocation.Pane), TabID: invocation.Window,
			})
		}
		read.ByInstance[name] = session{state: run, Agents: agents, Tabs: []staffingrex.InstanceTab{tab}, AgentsRead: true}
	}
	return computeDelivery(t.Context(), deliveryInput{Views: projectViews(serveEnv(t), source.Disk{}), Session: read, Now: time.Now()}).Apply
}

func receiveTopology(t *testing.T, name string) {
	t.Helper()
	r := readTopologyTeam(t, name)
	if err := seedTopologyReceipts(r, "apply", true); err != nil {
		t.Fatal(err)
	}
}

func TestRunTopologyApplyAndHireAreIsolated(t *testing.T) {
	f := newFixture(t)
	receiptTeam(t, f)
	seedTopologyRun(t, "demo")
	placeTopologyPanes(t, "demo", 1)
	seedTopologyRun(t, "second")
	placeTopologyPanes(t, "second", 10)
	original := openFigure(t, "demo")
	other := openFigure(t, "second")
	before := teamState(t, "demo").Members()
	edit := []settings.TemplateEdit{settings.AddWorkerEdit{From: "a", Purpose: "review", Profile: "claude-default"}}
	checked, bad := original.Inspect(original.Hash, edit, nil)
	if bad != nil || len(checked.Template.Graph.Workers) != 2 {
		t.Fatalf("check: %v", bad)
	}
	if _, bad := original.Save(other.Hash, edit, false); bad == nil || bad.Status != 409 {
		t.Fatalf("cross-run hash: %v", bad)
	}
	saved, bad := original.Save(original.Hash, edit, false)
	if bad != nil {
		t.Fatal(bad)
	}
	if _, err := applyInstanceState(RunningInstance{state: original.state}); err == nil {
		t.Fatal("an obsolete apply plan survived the edit")
	}
	if checked, bad := saved.Inspect(saved.Hash, nil, nil); bad != nil || len(checked.Template.Graph.Workers) != 2 {
		t.Fatalf("saved view: %v", bad)
	}
	if !saved.Modified || saved.Hash != openFigure(t, "demo").Hash || !reflect.DeepEqual(before, teamState(t, "demo").Members()) {
		t.Fatal("save changed receipts or version did not match")
	}
	if readFile(t, original.Path) != original.Text || openFigure(t, "second").Hash != other.Hash {
		t.Fatal("source or sibling changed")
	}
	if _, bad := original.Save(original.Hash, edit, false); bad == nil || bad.Status != 409 {
		t.Fatalf("stale edit: %v", bad)
	}
	plan := topologyDelivery(t, "demo", "second")
	if len(plan.Instances) != 1 || plan.Instances[0].Instance != "demo" || plan.Count != 1 || plan.Instances[0].Members[0].How != staffing.Reprompt {
		t.Fatalf("plan: %+v", plan)
	}
	receiveTopology(t, "demo")
	if got := topologyDelivery(t, "demo", "second"); got.Count != 0 {
		t.Fatalf("after apply: %+v", got)
	}
	workerFor := func(name string) (*staffing.MemberStart, *Resolved, error) {
		r := readTopologyTeam(t, name)
		worker, err := launcher.PrepareHire(r.ModelInstanceName(), r.Starts, r.Profiles, "reader", "review", "inspect", "a")
		return worker, r, err
	}
	if _, _, err := workerFor("second"); err == nil {
		t.Fatal("sibling accepted temporary purpose")
	}
	worker, run, err := workerFor("demo")
	if err != nil {
		t.Fatal(err)
	}
	store, err := staffingfile.Open()
	if err != nil {
		t.Fatal(err)
	}
	hire := staffing.Hire{Name: worker.Name.String(), From: worker.From.String(), Purpose: worker.Purpose,
		Tab: "worker:demo/reader", Time: fixedOpsTime()}
	if _, err := store.StageHire(run.ModelInstanceName(), run.generation, hire, worker.Kind); err != nil {
		t.Fatal(err)
	}
	withWorker := openFigure(t, "demo")
	if withWorker.Hash != saved.Hash {
		t.Fatal("hire invalidated topology")
	}
	node := func(name string) settings.NodeID { return settings.NodeID{Kind: settings.KindMember, Name: name} }
	collision := []settings.TemplateEdit{settings.AddMember("reader", "lead", "claude-default"), settings.AddEdgeEdit{From: node("a"), To: node("reader")}, settings.AddEdgeEdit{From: node("reader"), To: node("b")}}
	if _, bad := withWorker.Save(withWorker.Hash, collision, false); bad == nil || !strings.Contains(bad.Text, "demo-reader") {
		t.Fatalf("live worker name reused: %v", bad)
	}
	reset, bad := withWorker.Save(withWorker.Hash, nil, true)
	if bad != nil || reset.Modified || reset.Text != original.Text || len(teamState(t, "demo").Workers()) != 1 {
		t.Fatalf("reset: %v", bad)
	}
	if _, _, err := workerFor("demo"); err == nil {
		t.Fatal("removed permission survived reset")
	}
	receiveTopology(t, "demo")
	if got := topologyDelivery(t, "demo", "second"); got.Count != 0 {
		t.Fatalf("after reset: %+v", got)
	}
}

func TestRunTopologyRebasesOrReportsConflict(t *testing.T) {
	f := newFixture(t)
	receiptTeam(t, f)
	seedTopologyRun(t, "demo")
	placeTopologyPanes(t, "demo", 1)
	r := openFigure(t, "demo")
	op := settings.AddWorkerEdit{From: "a", Purpose: "review", Profile: "claude-default"}
	if _, bad := r.Save(r.Hash, []settings.TemplateEdit{op}, false); bad != nil {
		t.Fatal(bad)
	}
	path := filepath.Join(f.proj, ".hergy", "teams", "demo", "team.yaml")
	updated := strings.Replace(r.Text, "receipt test", "shared change", 1)
	writeFile(t, path, updated)
	merged := openFigure(t, "demo")
	if merged.Problem != "" || merged.Template.Description != "shared change" || len(merged.Template.Graph.Workers) != 2 {
		t.Fatalf("rebased figure: %+v", merged)
	}
	writeFile(t, path, strings.Replace(updated, "workers:\n", "workers:\n  - {from: a, purpose: review, profile: other}\n", 1))
	conflict := openFigure(t, "demo")
	if !strings.Contains(conflict.Problem, "review") {
		t.Fatalf("missing merge conflict: %q", conflict.Problem)
	}
	if _, bad := conflict.Save(conflict.Hash, []settings.TemplateEdit{op}, false); bad == nil || bad.Status != 409 {
		t.Fatalf("unresolved merge: %v", bad)
	}
	if _, bad := conflict.Save(conflict.Hash, nil, true); bad != nil {
		t.Fatal(bad)
	}
}

func TestApplyNamedRunDoesNotSelectItsSibling(t *testing.T) {
	plan := DeliveryPlan{Members: map[string]PlannedMember{}}
	for _, run := range []string{"demo", "second"} {
		id, _ := fixtureRunningTeam(run).Model()
		a := fixtureMemberName("a")
		full, err := id.Member(a)
		if err != nil {
			t.Fatal(err)
		}
		launch := staffing.Restore(staffing.Registration{Received: []staffing.Receipt{{Input: staffing.PromptInput{Agent: staffing.AgentRef{Member: staffing.MemberRef{Name: full.String()}}, Body: "before"}}}})
		comparison := launch.CompareApply(staffing.ApplySettings{Name: full.String()}, func(_, _ string) (*staffing.RebuiltPrompt, error) {
			return &staffing.RebuiltPrompt{Member: staffing.MemberStart{Prompt: "after"}}, nil
		}, nil)
		plan.Members[full.String()] = PlannedMember{Instance: RunningInstance{Name: fixtureSeen(run)},
			Start: staffing.MemberStart{Name: full, Short: a.Short()}, State: "idle",
			Plan: launch.PlanApply(full.String(), comparison, true, staffing.MemberStopped)}
		plan.Apply.Instances = append(plan.Apply.Instances, ApplyInstance{Instance: run, Members: []ApplyMember{{Name: full.String(), Short: "a"}}})
	}
	if _, err := selectApply(plan, staffing.ApplySelectionInput{Names: []string{"a"}}); err == nil {
		t.Fatal("ambiguous short name selected a team")
	}
	selection, err := selectApply(plan, staffing.ApplySelectionInput{Names: []string{"demo-a"}})
	if err != nil || len(selection.Selected) != 1 || selection.Selected[0].Instance.Name.String() != "demo" {
		t.Fatalf("full name selected %d teams, err=%v", len(selection.Selected), err)
	}
	if _, err = selectApply(plan, staffing.ApplySelectionInput{Instance: "second", Names: []string{"demo-a"}}); err == nil {
		t.Fatal("accepted a member of the wrong team")
	}
}
