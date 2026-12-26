package staffing

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/domain/name"
)

func TestDownExecutionDistinguishesPreviewRefusalAndSuccessfulRequests(t *testing.T) {
	teamInstance := name.Observe("demo")
	watcher := (PlannedPaneClose{Name: name.Observe("demo-turns"), Pane: "watch"}).CloseAttempt(teamInstance, false)
	worker := (PlannedPaneClose{Name: name.Observe("demo-helper"), Pane: "hire", Worker: true}).CloseAttempt(teamInstance, true)
	member := (PlannedPaneClose{Name: name.Observe("demo-lead"), Pane: "primary"}).CloseAttempt(teamInstance, false)
	var result DownExecution
	result.RecordClose(watcher, true, nil)
	result.RecordClose(worker, false, nil)
	result.RecordClose(member, false, errors.New("refused"))
	want := []DownPaneResult{{watcher, ClosePreviewed}, {worker, CloseRequestAccepted}, {member, CloseRequestRefused}}
	if !slices.Equal(result.Panes, want) || result.Counts() != (DownCounts{Watchers: 1, Workers: 1}) ||
		!watcher.Watcher || !worker.Caller || worker.Watcher || member.Watcher {
		t.Fatalf("attempts = %+v, counts = %+v", result.Panes, result.Counts())
	}
	if got := result.InstanceSummary(teamInstance, true, 1); got.Kind != DownCompleted || got.Count != 2 || got.Missing != 1 || !got.Dry {
		t.Fatalf("team summary = %+v", got)
	}
	if got := (DownExecution{}).InstanceSummary(teamInstance, true, 1); got.Kind != DownNothingVisible {
		t.Fatalf("absent team summary = %+v", got)
	}
	if got := (DownExecution{}).WorkerSummary(worker.Name, true, false); got.Kind != DownSkippedWorker || got.Target != worker.Name {
		t.Fatalf("absent worker summary = %+v", got)
	}
	if got := (DownExecution{}).WorkerSummary(worker.Name, false, true); got.Kind != DownCompleted || got.Count != 0 {
		t.Fatalf("tab-only close summary = %+v", got)
	}
}

func TestDownTimeoutKeepsPlanOrderBeforeOtherObservedPanes(t *testing.T) {
	teamInstance := name.Observe("demo")
	plan := InstanceDownPlan{Panes: []PlannedPaneClose{{Pane: "a"}, {Pane: "b"}}}
	remaining := []DownPlacement{
		{Pane: "c", Name: name.Observe("third")},
		{Pane: "b", Name: name.Observe("second")},
		{Pane: "a", Name: name.Observe("first")},
	}
	got := plan.InstanceTimeout(teamInstance, "caller", 200, remaining)
	want := []name.Seen{name.Observe("first"), name.Observe("second"), name.Observe("third")}
	if !slices.Equal(got.Remaining, want) || !got.Caller || got.Worker || got.Target != teamInstance || got.Milliseconds != 200 {
		t.Fatalf("team timeout = %+v", got)
	}
	worker := WorkerTimeout(name.Observe("worker"), 200, remaining)
	if !worker.Worker || worker.Caller || !slices.Equal(worker.Remaining, []name.Seen{want[2], want[1], want[0]}) {
		t.Fatalf("worker timeout = %+v", worker)
	}
}

func TestDownMemberLabelsKeepTemplateOrderThenSortExtraLabels(t *testing.T) {
	teamInstance := name.Observe("demo")
	read := InstanceDownState{Members: []name.Seen{
		name.Observe("demo-z"), name.Observe("demo-builder"), name.Observe("demo-turns"),
		name.Observe("demo-builder"), name.Observe("demo-a"), name.Observe("demo-lead"),
	}}
	lead, _ := name.ParseMemberName("lead")
	builder, _ := name.ParseMemberName("builder")
	members := []MemberStart{{Short: lead.Short()}, {Short: builder.Short()}}
	if got := read.MemberLabels(teamInstance, members); !slices.Equal(got, []string{"lead", "builder", "a", "z"}) {
		t.Fatalf("member labels = %q", got)
	}
}

func TestPlacementAndResendReportsKeepOnlyCompletedMembers(t *testing.T) {
	undelivered := errors.New("not confirmed")
	var placements PlacementReport
	placements.Record("missing-add", Start, undelivered, ReceiptUnconfirmed)
	placements.Record("added-first", Start, nil, ReceiptConfirmed)
	placements.Record("missing-restart", Refresh, undelivered, ReceiptUnconfirmed)
	placements.Record("restarted", Refresh, nil, ReceiptConfirmed)
	placements.Record("added-second", Start, nil, ReceiptConfirmed)
	if !slices.Equal(placements.Added, []string{"added-first", "added-second"}) ||
		!slices.Equal(placements.Restarted, []string{"restarted"}) {
		t.Fatalf("placements = %+v", placements)
	}
	var resends ResendReport
	resends.Record("first", nil)
	resends.Record("undelivered", undelivered)
	resends.Record("last", nil)
	if !slices.Equal(resends.Received, []string{"first", "last"}) {
		t.Fatalf("resends = %+v", resends)
	}
}

func TestAcceptedCloseRequestCanLeavePaneVisible(t *testing.T) {
	plan := Down{placements: []OwnedPane{{Pane: "member"}}}
	pane := (PlannedPaneClose{Pane: "member"}).CloseAttempt(name.Observe("demo"), false)
	var execution DownExecution
	execution.RecordClose(pane, false, nil)
	deadline := time.Unix(30, 0)
	execution.Outcome, _ = plan.CheckClosed([]PaneRef{pane.Pane}, deadline, deadline)
	if execution.Panes[0].Request != CloseRequestAccepted || !execution.Outcome.TimedOut() ||
		execution.Counts() != (DownCounts{Members: 1}) {
		t.Fatalf("execution = %+v, counts = %+v", execution, execution.Counts())
	}
}

func TestDownNoticeSelectsCloseKind(t *testing.T) {
	for _, tc := range []struct {
		name                    string
		caller, stopped, worker bool
		want                    DownNoticeKind
	}{
		{name: "member", want: DownClosingMember},
		{name: "worker", worker: true, want: DownClosingWorker},
		{name: "stopped worker", stopped: true, worker: true, want: DownClosingStopped},
		{name: "stopped caller", caller: true, stopped: true, want: DownClosingCaller},
		{name: "stopped worker caller", caller: true, stopped: true, worker: true, want: DownClosingWorkerCaller},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pane := DownPane{PlannedPaneClose: PlannedPaneClose{Pane: "member", Stopped: tc.stopped, Worker: tc.worker}, Caller: tc.caller}
			if got := pane.Notice(true); got.Kind != tc.want || got.Pane != pane || !got.Dry {
				t.Fatalf("notice = %+v, want kind %v for preview of %+v", got, tc.want, pane)
			}
		})
	}
}

func TestPlacementReportsOrderNoticesAndSuggestResendOnlyForAdditions(t *testing.T) {
	var report PlacementReport
	report.Instance, report.Tab, report.TabID, report.SuggestResend = "demo", "demo tab", "id", true
	report.Record("restarted", Refresh, nil, ReceiptConfirmed)
	if got := report.Notices(); len(got) != 1 || got[0].Kind != MembersRestarted {
		t.Fatalf("restart-only notices = %+v", got)
	}
	report.Record("added", Start, nil, ReceiptConfirmed)
	got := report.Notices()
	if len(got) != 3 || got[0].Kind != MembersRestarted || !slices.Equal(got[0].Members, []string{"restarted"}) ||
		got[1].Kind != MembersAdded || !slices.Equal(got[1].Members, []string{"added"}) ||
		got[1].Tab != report.Tab || got[1].TabID != report.TabID ||
		got[2].Kind != ResendSuggested || got[2].Instance != report.Instance {
		t.Fatalf("mixed placement notices = %+v", got)
	}
	report.SuggestResend = false
	if got := report.Notices(); len(got) != 2 || got[0].Kind != MembersRestarted || got[1].Kind != MembersAdded {
		t.Fatalf("placement notices without hint = %+v", got)
	}
}

func TestResendReportNoticesRequireRecipients(t *testing.T) {
	var report ResendReport
	report.Record("undelivered", errors.New("not confirmed"))
	if notice, ok := report.Notice(); ok {
		t.Fatalf("all failed resends produced %+v", notice)
	}
	report.Record("second", nil)
	report.Record("first", nil)
	if notice, ok := report.Notice(); !ok || notice.Kind != PromptsResent || !slices.Equal(notice.Members, []string{"second", "first"}) {
		t.Fatalf("successful resends produced %+v, %t", notice, ok)
	}
}

func TestPlacementRefusalKeepsMissingMembersInRequestOrder(t *testing.T) {
	teamInstance := name.Observe("demo")
	checks := PlacementChecks{
		{Short: "zulu", Action: Cannot},
		{Short: "lead", Action: Refresh},
		{Name: name.Observe("demo-new"), Action: Start},
		{Short: "alpha", Action: Cannot},
	}
	if got := checks.Refusal(teamInstance, false); got == nil || !slices.Equal(got.Members, []string{"zulu", "new", "alpha"}) {
		t.Fatalf("refresh placement refusal = %+v", got)
	}
	if got := checks.Refusal(teamInstance, true); got == nil || !slices.Equal(got.Members, []string{"zulu", "alpha"}) {
		t.Fatalf("apply placement refusal = %+v", got)
	}
	if got := checks[1:3].Refusal(teamInstance, true); got != nil {
		t.Fatalf("allowed placements refused: %+v", got)
	}
}
