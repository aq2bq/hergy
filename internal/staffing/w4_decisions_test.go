package staffing

import (
	"slices"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/domain/name"
)

func TestLaunchNamingChoosesDefaultAndAlternative(t *testing.T) {
	naming := LaunchNaming{Template: "demo"}
	for raw, want := range map[string]string{"": "demo", " \t": "demo", " other ": "other"} {
		if got, err := naming.Resolve(raw); got != want || err != nil {
			t.Errorf("Resolve(%q) = %q, %v; want %q", raw, got, err, want)
		}
	}
	if _, err := naming.Resolve("two words"); err == nil {
		t.Error("accepted an invalid explicit name")
	}
	if got := naming.Alternative("project"); got != "demo-project" {
		t.Errorf("Alternative = %q", got)
	}
}

func TestStartupInitialObservationAndTimeout(t *testing.T) {
	var question StartupQuestion
	for _, tc := range []struct {
		readiness MemberReadiness
		want      StartupDecision
	}{
		{MemberStopped, StartupDecision{Ready: true}},
		{MemberWaitingForPermission, StartupDecision{Question: true}},
		{MemberWorking, StartupDecision{}},
		{MemberUnobserved, StartupDecision{}},
	} {
		if got := question.ObserveInitial(tc.readiness); got != tc.want {
			t.Errorf("ObserveInitial(%v) = %+v, want %+v", tc.readiness, got, tc.want)
		}
	}
	if StartupTimeout(0) != 30000 || StartupTimeout(8000) != 8000 || StartupPollInterval != 150*time.Millisecond || PromptConfirmationMS != 5000 {
		t.Fatal("startup or confirmation timing changed")
	}
	for value, want := range map[int]bool{0: false, 3000: false, 3001: true, 300000: true, 300001: false} {
		if AllowsStartupTimeout(value) != want {
			t.Errorf("AllowsStartupTimeout(%d) != %t", value, want)
		}
	}
}

func TestPreferredStatusReportRanksUrgencyBeforeRecency(t *testing.T) {
	now := time.Unix(100, 0)
	reports := []StatusReport{
		{Readiness: MemberWaitingForPermission, Updated: now},
		{Readiness: MemberWorking, Updated: now.Add(time.Second)},
		{ReportedError: true, Updated: now.Add(2 * time.Second)},
		{Readiness: MemberStopped, Updated: now.Add(3 * time.Second)},
		{Updated: now.Add(4 * time.Second)},
	}
	for i := range reports {
		if got := PreferredStatusReport(reports[i:]); got != 0 {
			t.Errorf("ranked reports from %d chose index %d", i, got)
		}
	}
	newer := StatusReport{Readiness: MemberWorking, Updated: now.Add(time.Hour)}
	if got := PreferredStatusReport([]StatusReport{reports[1], newer, newer}); got != 1 {
		t.Errorf("equal ranks selected %d, want first newest", got)
	}
	if got := PreferredStatusReport([]StatusReport{{}}); got != -1 {
		t.Errorf("unobserved report selected %d", got)
	}
}

func TestApplyBatchesPreserveSelectionAndPrioritizePlacements(t *testing.T) {
	batches := ApplyBatches([]ApplyCandidate{
		{Instance: "b", Plan: Plan{action: Reprompt}},
		{Instance: "a", Plan: Plan{action: Reprompt}},
		{Instance: "b", Plan: Plan{action: Start}},
		{Instance: "b", Plan: Plan{action: Refresh}},
		{Instance: "b", Plan: Plan{action: Reprompt}},
	})
	if len(batches) != 2 || batches[0].Instance != "b" || batches[1].Instance != "a" ||
		!slices.Equal(batches[0].Members, []int{0, 2, 3, 4}) ||
		!slices.Equal(batches[0].Placements, []int{2, 3}) ||
		!slices.Equal(batches[0].Resends, []int{0, 4}) {
		t.Fatalf("batches = %+v", batches)
	}
	phases := batches[0].Phases()
	if len(phases) != 2 || phases[0].Kind != ApplyPlace || phases[1].Kind != ApplyResend ||
		!slices.Equal(phases[0].Members, []int{2, 3}) || !slices.Equal(phases[1].Members, []int{0, 4}) {
		t.Fatalf("execution phases = %+v", phases)
	}
}

func TestApplyRosterSeparatesMissingPanesAndMissingReports(t *testing.T) {
	launch := Restore(Registration{Received: []Receipt{
		{Input: PromptInput{Agent: AgentRef{Member: MemberRef{Name: "old"}}}},
		{Input: PromptInput{Agent: AgentRef{Member: MemberRef{Name: "old-absent"}}}},
	}})
	defined := map[string]ApplyComparison{
		"absent": {defined: true},
		"live":   {defined: true, promptChanged: true},
	}
	roster := launch.PlanApplyRoster(defined, map[string]MemberReadiness{
		"live": MemberUnobserved, "old": MemberStopped, "hire": MemberStopped,
	}, true)
	plans := roster.Members
	if len(plans) != 3 || plans["absent"].Action() != Start ||
		plans["live"].ApplyBlock() != ApplyMemberNotReady || plans["old"].ApplyBlock() != ApplyMemberRemoved {
		t.Fatalf("plans = %+v", plans)
	}
}

func TestApplyRosterListsBrokenTemplateOnlyWithLiveObservations(t *testing.T) {
	var launch *Launch
	if launch.PlanApplyRoster(nil, nil, false).Broken {
		t.Fatal("listed a broken template without a live agent")
	}
	roster := launch.PlanApplyRoster(nil, map[string]MemberReadiness{"worker": MemberUnobserved}, false)
	if !roster.Broken || len(roster.Members) != 0 {
		t.Fatalf("broken roster = %+v", roster)
	}
}

func TestLegacyWorkerPanesPreserveLabelAndLiveNamePriority(t *testing.T) {
	worker, other := name.Observe("demo-helper"), name.Observe("demo-peer")
	panes := []DownPlacement{
		{Pane: "worker-label", Name: worker, Tab: "tab"},
		{Pane: "other-label", Name: other, Tab: "tab"},
		{Pane: "no-label", Tab: "tab"},
		{Pane: "stopped", Name: worker, Tab: "tab"},
		{Pane: "elsewhere", Name: worker, Tab: "other"},
	}
	agents := []DownPlacement{
		{Pane: "worker-label", Name: other}, {Pane: "other-label", Name: worker},
		{Pane: "no-label", Name: worker}, {Pane: "no-label", Name: other},
	}
	want := []PlannedPaneClose{
		{Name: worker, Pane: "worker-label", Worker: true},
		{Name: worker, Pane: "no-label", Worker: true},
		{Name: worker, Pane: "stopped", Worker: true, Stopped: true},
	}
	got, otherPanes := LegacyWorkerPanes("tab", worker, panes, agents)
	if !otherPanes || !slices.Equal(got, want) {
		t.Fatalf("legacy panes = %+v, shared tab %t", got, otherPanes)
	}
}

func TestDownTargetSelectionPrefersRegistrationAndRejectsAmbiguity(t *testing.T) {
	request := DownRequest("demo")
	if request.AfterRegistrationRead(true) != DownUseRegistration ||
		request.AfterRegistrationRead(false) != DownReadAll || DownRequest("").AfterRegistrationRead(false) != DownUseCandidates {
		t.Fatal("registration lookup changed")
	}
	teamInstance := name.Observe("demo")
	worker := DownWorkerName{Instance: teamInstance, Short: teamInstance, Agent: name.Observe("demo-demo")}
	teamInstances := []name.Seen{teamInstance}
	workers := []DownWorkerName{worker}
	if got := request.Select(teamInstances, workers); got.Refusal != DownBoth {
		t.Fatalf("team and worker collision = %+v", got)
	}
	if got := DownRequest("demo-demo").Select(teamInstances, workers); !slices.Equal(got.Workers, workers) || got.Refusal != DownNoRefusal {
		t.Fatalf("full worker name = %+v", got)
	}
	if got := DownRequest("").Select(teamInstances, workers); got.Instance != teamInstance || got.Refusal != DownNoRefusal {
		t.Fatalf("implicit team = %+v", got)
	}
	if got := request.Select(nil, append(workers, worker)); got.Refusal != DownAmbiguousWorker {
		t.Fatalf("ambiguous worker = %+v", got)
	}
}

func TestDownCandidatesAddOnlyRegisteredUnseenLaunches(t *testing.T) {
	running := []name.Seen{name.Observe("visible")}
	visible := Restore(Registration{Ref: "old", Instance: "visible"})
	stopped := Restore(Registration{Ref: "new", Instance: "stopped"})
	if got := RegisteredDownCandidates(running, []*Launch{nil, visible, stopped, stopped}); !slices.Equal(got, []int{2}) {
		t.Fatalf("registered candidates = %v", got)
	}
}

func TestDownWaitHoldsCallerAndLimitsWorkerScope(t *testing.T) {
	caller := PlannedPaneClose{Pane: "caller"}
	others := []PlannedPaneClose{{Pane: "a"}, {Pane: "b"}}
	plan := InstanceDownPlan{Caller: &caller, Panes: others}
	phases := plan.ClosePhases()
	if len(phases) != 2 || phases[0].Keep != caller.Pane || !slices.Equal(phases[0].Panes, others) ||
		phases[1].Keep != "" || !slices.Equal(phases[1].Panes, []PlannedPaneClose{caller}) {
		t.Fatalf("phases = %+v", phases)
	}
	refs := []PaneRef{"a", "caller", "b", "unowned"}
	worker := Down{launch: "worker"}
	wait := DownWaitScope{Keep: "caller", Only: []PaneRef{"caller", "b"}, Worker: worker}
	current, indexes := wait.Observed(Down{launch: "team"}, refs)
	if current.launch != worker.launch || !slices.Equal(indexes, []int{2}) {
		t.Fatalf("waiting for %+v at %v", current, indexes)
	}
	if got := PaneCloseOrder(refs, caller.Pane); !slices.Equal(got, []int{0, 2, 3, 1}) {
		t.Fatalf("close order = %v", got)
	}
	if !WorkerTabClose(true, false) || WorkerTabClose(false, false) || WorkerTabClose(true, true) {
		t.Fatal("worker tab eligibility changed")
	}
	panes := Down{placements: []OwnedPane{{Pane: "worker"}}}
	visible := []DownPlacement{{Pane: "unowned", Tab: "tab"}, {Pane: "worker", Tab: "moved"}, {Pane: "elsewhere", Tab: "other"}}
	chosen, hasOther := panes.ObservedWorkerPanes(visible, "tab")
	if !slices.Equal(chosen, []int{1}) || !hasOther {
		t.Fatalf("worker pane scope was %v, occupied: %v", chosen, hasOther)
	}
	if _, hasOther := panes.ObservedWorkerPanes(visible[1:], "tab"); hasOther {
		t.Fatal("unrelated windows kept the worker tab")
	}
	state := InstanceDownState{Members: []name.Seen{name.Observe("demo-lead")}}
	if !state.Stopped() || (InstanceDownState{}).Stopped() {
		t.Fatal("stopped team needs a visible pane")
	}
	state.LiveMembers = state.Members
	if state.Stopped() {
		t.Fatal("team with a live member counted as stopped")
	}
	defined := []name.Seen{name.Observe("demo-next")}
	if roster, stopped := state.Roster(defined, true); stopped || !slices.Equal(roster, defined) {
		t.Fatalf("readable live roster = %v, stopped %v", roster, stopped)
	}
	if roster, stopped := state.Roster(defined, false); stopped || !slices.Equal(roster, state.LiveMembers) {
		t.Fatalf("unreadable live roster = %v, stopped %v", roster, stopped)
	}
	state.LiveMembers = nil
	if roster, stopped := state.Roster(defined, false); !stopped || !slices.Equal(roster, state.Members) {
		t.Fatalf("stopped roster = %v, stopped %v", roster, stopped)
	}
}

func TestReplacementNeedsTheExpectedStoppedMember(t *testing.T) {
	if CheckLiveReplacement("lead", "other", MemberWorking) != ReplacementWrongMember ||
		CheckLiveReplacement("lead", "lead", MemberWorking) != ReplacementAgentNotReady ||
		CheckLiveReplacement("lead", "lead", MemberStopped) != LiveReplacementAllowed {
		t.Fatal("live replacement admission changed")
	}
}
