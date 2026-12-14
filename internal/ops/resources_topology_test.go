package ops

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/definition"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/ops/internal/runningstate"
	"github.com/aq2bq/hergy/internal/source"
)

func openFigure(t *testing.T, name string) RunTopology {
	t.Helper()
	env := serveEnv(t)
	cat := env.Catalog(source.Disk{})
	ref, err := NewResourceRef(domainplace.Definition, domainplace.In(env.ProjectRoot), "demo")
	if err != nil {
		t.Fatal(err)
	}
	runs := []PromptRun{{Team: fixtureRunningTeam(name), Project: env.ProjectRoot}}
	r, bad := (ResourceScope{Catalog: cat}).OpenTopology(ref, name, runs)
	if bad != nil {
		t.Fatal(bad)
	}
	return r
}

func TestRunTopologyApplyAndHireAreIsolated(t *testing.T) {
	f := newFixture(t)
	receiptTeam(t, f)
	mustRun(t, "up", "demo")
	mustRun(t, "up", "demo", "--as", "second")
	original := openFigure(t, "demo")
	other := openFigure(t, "second")
	before := teamState(t, "demo").Members()
	edit := []definition.Op{definition.AddWorker("a", "review", "claude-default")}
	checked, bad := original.Inspect(original.Hash, edit, nil)
	if bad != nil || len(checked.Definition.Graph.Workers) != 2 {
		t.Fatalf("check: %v", bad)
	}
	if _, bad := original.Save(other.Hash, edit, false); bad == nil || bad.Status != 409 {
		t.Fatalf("cross-run hash: %v", bad)
	}
	saved, bad := original.Save(original.Hash, edit, false)
	if bad != nil {
		t.Fatal(bad)
	}
	if _, err := applyTeamState(RunningTeam{state: original.state}); err == nil {
		t.Fatal("an obsolete apply plan survived the edit")
	}
	if checked, bad := saved.Inspect(saved.Hash, nil, nil); bad != nil || len(checked.Definition.Graph.Workers) != 2 {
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
	plan := newActivityRead(serveEnv(t)).Apply()
	if len(plan.Teams) != 1 || plan.Teams[0].Team != "demo" || plan.Count != 1 || plan.Teams[0].Members[0].How != ApplyResend {
		t.Fatalf("plan: %+v", plan)
	}
	mustRun(t, "apply", "a", "--team", "demo")
	if got := newActivityRead(serveEnv(t)).Apply(); got.Count != 0 {
		t.Fatalf("after apply: %+v", got)
	}
	hire := []string{"hire", "reader", "--purpose", "review", "--task", "inspect", "--from", "a", "--team"}
	if plan, err := runExpectingError(t, strings.NewReader(""), append(hire, "second", "--dry")...); err == nil {
		t.Fatalf("sibling accepted temporary purpose: %s", plan)
	}
	mustRun(t, append(hire, "demo")...)
	withWorker := openFigure(t, "demo")
	if withWorker.Hash != saved.Hash {
		t.Fatal("hire invalidated topology")
	}
	node := func(name string) definition.NodeID { return definition.NodeID{Kind: definition.KindMember, Name: name} }
	collision := []definition.Op{definition.AddMember("reader", "lead", "claude-default"), definition.AddTurn(node("a"), node("reader")), definition.AddTurn(node("reader"), node("b"))}
	if _, bad := withWorker.Save(withWorker.Hash, collision, false); bad == nil || !strings.Contains(bad.Text, "demo-reader") {
		t.Fatalf("live worker name reused: %v", bad)
	}
	reset, bad := withWorker.Save(withWorker.Hash, nil, true)
	if bad != nil || reset.Modified || reset.Text != original.Text || len(teamState(t, "demo").Workers()) != 1 {
		t.Fatalf("reset: %v", bad)
	}
	if plan, err := runExpectingError(t, strings.NewReader(""), append(hire, "demo", "--dry")...); err == nil {
		t.Fatalf("removed permission survived reset: %s", plan)
	}
	mustRun(t, "apply", "a", "--team", "demo")
	if got := newActivityRead(serveEnv(t)).Apply(); got.Count != 0 {
		t.Fatalf("after reset: %+v", got)
	}
}

func TestRunTopologyMemberTurnsAndReplacement(t *testing.T) {
	f := newFixture(t)
	receiptTeam(t, f)
	mustRun(t, "up", "demo")
	r := openFigure(t, "demo")
	node := func(name string) definition.NodeID { return definition.NodeID{Kind: definition.KindMember, Name: name} }
	edits := []definition.Op{definition.AddMember("helper", "lead", "claude-default"), definition.AddTurn(node("a"), node("helper")), definition.AddTurn(node("helper"), node("b"))}
	if _, bad := r.Save(r.Hash, edits[:1], false); bad == nil {
		t.Fatal("unreachable member was accepted")
	}
	if _, bad := r.Save(r.Hash, []definition.Op{definition.Description("other")}, false); bad == nil {
		t.Fatal("description was editable")
	}
	saved, bad := r.Save(r.Hash, edits, false)
	if bad != nil {
		t.Fatal(bad)
	}
	if got := mustRun(t, "apply", "--dry"); !strings.Contains(got, "helper") {
		t.Fatalf("missing new member: %s", got)
	}
	// The launcher needs an existing pane to split. The receipt fixture
	// normally reports agents but no panes.
	script := readFile(t, os.Getenv("HERGY_HERDR"))
	f.herdr(t, strings.Replace(script, `"panes":[]`, `"panes":[{"pane_id":"p-demo-a","label":"demo-a","tab_id":"t1"}]`, 1))
	mustRun(t, "apply", "helper")
	if got := memberReceipts(teamState(t, "demo"))["demo-helper"]; !strings.Contains(got.Prompt, "demo-b") {
		t.Fatalf("missing turn: %s", got.Prompt)
	}
	state := teamState(t, "demo")
	store, err := runningstate.Open()
	if err != nil {
		t.Fatal(err)
	}
	if err = store.End(state.Name()); err != nil {
		t.Fatal(err)
	}
	if _, bad = saved.Save(saved.Hash, nil, true); bad == nil || bad.Status != 409 {
		t.Fatalf("closed: %v", bad)
	}
	if _, err = store.Begin(state.Name(), state.Launch()); err != nil {
		t.Fatal(err)
	}
	next := openFigure(t, "demo")
	if next.Modified || next.Hash == r.Hash || next.Text != r.Text {
		t.Fatal("next run inherited the previous figure")
	}
	if _, bad = r.Save(r.Hash, edits, false); bad == nil || bad.Status != 409 {
		t.Fatalf("replaced: %v", bad)
	}
}

func TestRunTopologyRebasesOrReportsConflict(t *testing.T) {
	f := newFixture(t)
	receiptTeam(t, f)
	mustRun(t, "up", "demo")
	r := openFigure(t, "demo")
	op := definition.AddWorker("a", "review", "claude-default")
	if _, bad := r.Save(r.Hash, []definition.Op{op}, false); bad != nil {
		t.Fatal(bad)
	}
	path := filepath.Join(f.proj, ".hergy", "teams", "demo", "team.yaml")
	updated := strings.Replace(r.Text, "receipt test", "shared change", 1)
	writeFile(t, path, updated)
	merged := openFigure(t, "demo")
	if merged.Problem != "" || merged.Definition.Description != "shared change" || len(merged.Definition.Graph.Workers) != 2 {
		t.Fatalf("rebased figure: %+v", merged)
	}
	writeFile(t, path, strings.Replace(updated, "workers:\n", "workers:\n  - {from: a, purpose: review, profile: other}\n", 1))
	conflict := openFigure(t, "demo")
	if !strings.Contains(conflict.Problem, "review") {
		t.Fatalf("missing merge conflict: %q", conflict.Problem)
	}
	if _, bad := conflict.Save(conflict.Hash, []definition.Op{op}, false); bad == nil || bad.Status != 409 {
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
		plan.Members[full.String()] = PlannedMember{Team: RunningTeam{Name: fixtureSeen(run)}, Start: definition.Start{Name: full, Short: a.Short()}, Changed: true, How: ApplyResend, State: "idle"}
		plan.Apply.Teams = append(plan.Apply.Teams, ApplyTeam{Team: run, Members: []ApplyMember{{Name: full.String(), Short: "a"}}})
	}
	if _, err := selectApply(plan, ApplySelectionInput{Names: []string{"a"}}); err == nil {
		t.Fatal("ambiguous short name selected a team")
	}
	selection, err := selectApply(plan, ApplySelectionInput{Names: []string{"demo-a"}})
	if err != nil || len(selection.Selected) != 1 || selection.Selected[0].Team.Name.String() != "demo" {
		t.Fatalf("full name selected %d teams, err=%v", len(selection.Selected), err)
	}
	if _, err = selectApply(plan, ApplySelectionInput{Team: "second", Names: []string{"demo-a"}}); err == nil {
		t.Fatal("accepted a member of the wrong team")
	}
}
