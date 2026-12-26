package staffing

import (
	"slices"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/domain/name"
)

func TestPlanDownIncludesOnlyPlacedAndRetainedInvocations(t *testing.T) {
	launch := Restore(Registration{
		Ref: "run",
		Invocations: map[string]Invocation{
			"demo-current":  {Label: "demo-current", Pane: "current", Window: "tab"},
			"demo-starting": {Label: "demo-starting"},
		},
		Replacements: map[string]Replacement{
			"demo-current": {Previous: Invocation{Label: "demo-current", Pane: "awaiting-cleanup", Window: "tab"}, Stage: CleanupPending},
			"demo-other":   {Previous: Invocation{Label: "demo-other", Pane: "replaced", Window: "tab"}, Stage: Replaced},
		},
	})
	plan := launch.PlanDown()
	if got := plan.Panes(); !slices.Equal(got, []PaneRef{"current", "awaiting-cleanup"}) {
		t.Fatalf("owned panes = %v", got)
	}
	placements := plan.Placements()
	placements[0].Pane = "foreign"
	if got := plan.Placements()[0]; got.Pane != "current" || got.Label != "demo-current" || got.Window != "tab" {
		t.Fatalf("plan placement = %+v", got)
	}
}

func TestPlanTeamDownOrdersVisiblePanesAndHoldsTheCaller(t *testing.T) {
	teamInstance := name.Observe("demo")
	lead, builder, worker := name.Observe("demo-lead"), name.Observe("demo-builder"), name.Observe("demo-worker")
	lost, watching := name.Observe("demo-lost"), name.Observe("demo-turns")
	agents := []DownPlacement{{lead, "lead", "team"}, {worker, "worker", "worker"}, {lost, "gone", "team"}}
	observed := InstanceDownObservation{
		Live: agents, LiveAtPaneRead: agents,
		Visible: []DownPlacement{
			{watching, "watcher", "renamed"},
			{name.Observe("other"), "lead", "team"},
			{builder, "builder", "team"},
			{worker, "worker", "worker"},
			{builder, "old-builder", "team"},
		},
		Hires:    map[PaneRef]HireRef{"worker": {Name: worker.String(), At: time.Unix(1, 0)}},
		PaneTabs: map[string]name.Seen{"team": teamInstance, "worker": name.Observe("worker:demo/worker"), "renamed": name.Observe("renamed")},
	}
	plan := PlanInstanceDown(teamInstance, []name.Seen{builder, lead, lost}, observed, "worker")
	want := []PlannedPaneClose{
		{Name: builder, Pane: "builder", Stopped: true},
		{Name: lead, Pane: "lead"},
		{Name: builder, Pane: "old-builder", Stopped: true},
		{Name: watching, Pane: "watcher", Stopped: true},
	}
	if !slices.Equal(plan.Panes, want) || !slices.Equal(plan.Missing, []name.Seen{lost}) {
		t.Fatalf("close plan = %+v, want panes %v and missing %s", plan, want, lost)
	}
	if plan.Caller == nil || *plan.Caller != (PlannedPaneClose{Name: worker, Pane: "worker", Worker: true}) {
		t.Fatalf("caller close = %+v", plan.Caller)
	}
}

func TestCheckReplacementPaneRefusesTheCallerBeforeOccupancy(t *testing.T) {
	for _, tc := range []struct {
		pane, caller PaneRef
		occupied     bool
		want         ReplacementRefusal
	}{
		{"pane", "pane", false, ReplacementOwnPane},
		{"pane", "pane", true, ReplacementOwnPane},
		{"pane", "elsewhere", true, ReplacementBusyPane},
		{"pane", "elsewhere", false, ReplacementAllowed},
		{"", "", false, ReplacementAllowed},
	} {
		if got := CheckReplacementPane(tc.pane, tc.caller, tc.occupied); got != tc.want {
			t.Errorf("replacement for %+v = %v", tc, got)
		}
	}
}

func TestConflictingStartNamesRetainsRequestOrder(t *testing.T) {
	teamInstance, err := name.ParseInstanceName("demo")
	if err != nil {
		t.Fatal(err)
	}
	var members []MemberStart
	for _, short := range []string{"builder", "lead", "builder", "other"} {
		member, err := name.ParseMemberName(short)
		if err != nil {
			t.Fatal(err)
		}
		label, err := teamInstance.Member(member)
		if err != nil {
			t.Fatal(err)
		}
		members = append(members, MemberStart{Name: label})
	}
	occupied := []string{"demo-lead", "demo-builder", "demo-builder", "other"}
	want := []string{"demo-builder", "demo-lead", "demo-builder"}
	if got := ConflictingStartNames(members, occupied); !slices.Equal(got, want) {
		t.Fatalf("conflicting names = %v, want %v", got, want)
	}
}

func TestStartupQuestionConfirmsReadinessWithAnInjectedClock(t *testing.T) {
	at := time.Unix(10, 0)
	var question StartupQuestion
	for _, step := range []struct {
		readiness MemberReadiness
		wait      time.Duration
		ready     bool
	}{
		{MemberWaitingForPermission, 200 * time.Millisecond, false},
		{MemberWorking, 200 * time.Millisecond, false},
		{MemberUnobserved, 200 * time.Millisecond, false},
		{MemberStopped, time.Second, false},
		{MemberWaitingForPermission, 0, false},
		{MemberWaitingForPermission, 200 * time.Millisecond, false},
		{MemberStopped, time.Second, false},
		{MemberStopped, 0, true},
	} {
		got := question.Observe(at, step.readiness)
		if want := at.Add(step.wait); got.Ready != step.ready || !got.ReadAt.Equal(want) {
			t.Fatalf("startup with %v = %+v, want ready %v, read at %v", step.readiness, got, step.ready, want)
		}
		at = got.ReadAt
	}
}

func TestLaunchDownWaitsForEveryOwnedPaneBeforeEndingTheLaunch(t *testing.T) {
	launch := Restore(Registration{
		Ref: "launch",
		Invocations: map[string]Invocation{
			"lead": {ID: "invocation", Label: "lead", Window: "window", Pane: "pane"},
		},
		Replacements: map[string]Replacement{
			"lead": {Stage: CleanupPending, Previous: Invocation{ID: "previous", Label: "lead", Window: "window", Pane: "old-pane"}},
		},
	})
	plan := launch.PlanDown()
	now := time.Unix(100, 0)
	deadline := now.Add(250 * time.Millisecond)
	present := []PaneRef{"old-pane"}
	waiting, delay := plan.CheckClosed(present, now, deadline)
	if delay != 200*time.Millisecond || launch.CanFinishDown(waiting) {
		t.Fatalf("can finish with an old pane still visible: %+v, delay %s", waiting, delay)
	}
	_, delay = plan.CheckClosed(present, now.Add(200*time.Millisecond), deadline)
	if delay != 50*time.Millisecond {
		t.Fatalf("last wait = %s", delay)
	}
	timedOut, delay := plan.CheckClosed(present, deadline, deadline)
	if !timedOut.TimedOut() || delay != 0 || launch.CanFinishDown(timedOut) {
		t.Fatalf("can finish after timeout: %+v, delay %s", timedOut, delay)
	}
	for _, failure := range []PaneCloseResult{CloseRefused, CloseUnreadable} {
		result := IncompleteDown(PaneClose{Pane: "old-pane", Result: failure})
		if launch.CanFinishDown(result) {
			t.Errorf("can finish after %v", failure)
		}
	}
	finished, delay := plan.CheckClosed(nil, deadline, deadline)
	if delay != 0 || !launch.CanFinishDown(finished) {
		t.Fatalf("all owned panes gone: %+v, delay %s", finished, delay)
	}
	changed := launch.Registration()
	changed.Invocations["new"] = Invocation{ID: "new", Pane: "new-pane"}
	if Restore(changed).CanFinishDown(finished) {
		t.Fatal("finished a launch with a pane placed after the final observation")
	}
}

func TestWorkerDownNeedsItsOwnCompletedClose(t *testing.T) {
	launch := Restore(Registration{
		Ref:   "launch",
		Hires: []Hire{{Name: "demo-worker", Time: time.Unix(99, 0)}},
		Invocations: map[string]Invocation{
			"demo-worker": {Label: "demo-worker", Pane: "worker-pane"},
			"demo-lead":   {Label: "demo-lead", Pane: "lead-pane"},
		},
	})
	plan, ok := launch.PlanWorkerDown("demo-worker")
	if !ok {
		t.Fatal("no worker plan")
	}
	at := time.Unix(100, 0)
	timeout, _ := plan.CheckClosed([]PaneRef{"worker-pane"}, at, at)
	if launch.CanFinishWorkerDown(plan, timeout) {
		t.Fatal("deleted a hire with a visible pane")
	}
	closed, _ := plan.CheckClosed(nil, at, at)
	if launch.CanFinishDown(closed) || !launch.CanFinishWorkerDown(plan, closed) {
		t.Fatal("did not distinguish a hire's completed close from launch completion")
	}
}

func TestWorkerDownRejectsAnotherHiresCloseWithTheSamePaneSet(t *testing.T) {
	at := time.Unix(100, 0)
	launch := Restore(Registration{
		Ref: "launch",
		Hires: []Hire{
			{Name: "demo-reviewer", Time: at},
			{Name: "demo-builder", Time: at},
		},
	})
	reviewer, reviewerFound := launch.PlanWorkerDown("demo-reviewer")
	builder, builderFound := launch.PlanWorkerDown("demo-builder")
	if !reviewerFound || !builderFound || len(reviewer.Panes()) != 0 || len(builder.Panes()) != 0 {
		t.Fatal("expected two registered hires with empty pane sets")
	}

	closed, _ := reviewer.CheckClosed(nil, at, at)
	if !launch.CanFinishWorkerDown(reviewer, closed) {
		t.Fatal("close result did not authorize finishing its own hire")
	}
	if launch.CanFinishWorkerDown(builder, closed) {
		t.Fatal("reviewer's close result authorized finishing the builder's hire")
	}
}
