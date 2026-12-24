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
	team := name.Observe("demo")
	lead, builder, worker := name.Observe("demo-lead"), name.Observe("demo-builder"), name.Observe("demo-worker")
	lost, watching := name.Observe("demo-lost"), name.Observe("demo-turns")
	agents := []DownPlacement{{lead, "lead", "team"}, {worker, "worker", "worker"}, {lost, "gone", "team"}}
	observed := TeamDownObservation{
		Live: agents, LiveAtPaneRead: agents,
		Visible: []DownPlacement{
			{watching, "watcher", "renamed"},
			{name.Observe("other"), "lead", "team"},
			{builder, "builder", "team"},
			{worker, "worker", "worker"},
			{builder, "old-builder", "team"},
		},
		WorkerTabs: map[string]name.Seen{"worker": name.Observe("worker:demo/worker")},
		PaneTabs:   map[string]name.Seen{"team": team, "worker": name.Observe("worker:demo/worker"), "renamed": name.Observe("renamed")},
	}
	plan := PlanTeamDown(team, []name.Seen{builder, lead, lost}, observed, "worker")
	want := []PaneClose{
		{Name: builder, Pane: "builder", Stopped: true},
		{Name: lead, Pane: "lead"},
		{Name: builder, Pane: "old-builder", Stopped: true},
		{Name: watching, Pane: "watcher", Stopped: true},
	}
	if !slices.Equal(plan.Panes, want) || !slices.Equal(plan.Missing, []name.Seen{lost}) {
		t.Fatalf("close plan = %+v, want panes %v and missing %s", plan, want, lost)
	}
	if plan.Caller == nil || *plan.Caller != (PaneClose{Name: worker, Pane: "worker", Worker: true}) {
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
	team, err := name.ParseTeamName("demo")
	if err != nil {
		t.Fatal(err)
	}
	var members []MemberStart
	for _, short := range []string{"builder", "lead", "builder", "other"} {
		member, err := name.ParseMemberName(short)
		if err != nil {
			t.Fatal(err)
		}
		label, err := team.Member(member)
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
