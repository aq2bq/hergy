package staffing

import (
	"errors"
	"reflect"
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
	teamSummary := result.InstanceSummary(teamInstance, true, 1).Detail()
	if got, ok := teamSummary.(DownCompleted); !ok || got.Count != 2 || got.Missing != 1 || !got.Dry {
		t.Fatalf("team summary = %+v", teamSummary)
	}
	absentTeam := (DownExecution{}).InstanceSummary(teamInstance, true, 1).Detail()
	if _, ok := absentTeam.(DownNothingVisible); !ok {
		t.Fatalf("absent team summary = %+v", absentTeam)
	}
	workerSummary := (DownExecution{}).WorkerSummary(worker.Name, true, false).Detail()
	if got, ok := workerSummary.(DownSkippedWorker); !ok || got.Target != worker.Name {
		t.Fatalf("absent worker summary = %+v", workerSummary)
	}
	tabSummary := (DownExecution{}).WorkerSummary(worker.Name, false, true).Detail()
	if got, ok := tabSummary.(DownCompleted); !ok || got.Count != 0 {
		t.Fatalf("tab-only close summary = %+v", tabSummary)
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
	preview := PaneCloseNotice{Pane: "member", Dry: true}
	for _, tc := range []struct {
		name                    string
		caller, stopped, worker bool
		want                    DownNoticeDetail
	}{
		{name: "member", want: DownClosingMember{preview}},
		{name: "worker", worker: true, want: DownClosingWorker{preview}},
		{name: "stopped worker", stopped: true, worker: true, want: DownClosingStopped{preview}},
		{name: "stopped caller", caller: true, stopped: true, want: DownClosingCaller{preview}},
		{name: "stopped worker caller", caller: true, stopped: true, worker: true, want: DownClosingWorkerCaller{preview}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pane := DownPane{PlannedPaneClose: PlannedPaneClose{Pane: "member", Stopped: tc.stopped, Worker: tc.worker}, Caller: tc.caller}
			if got := pane.Notice(true).Detail(); got != tc.want {
				t.Fatalf("notice = %T %+v, want %T %+v", got, got, tc.want, tc.want)
			}
		})
	}
}

func TestPlacementReportsOrderNoticesAndSuggestResendOnlyForAdditions(t *testing.T) {
	var report PlacementReport
	report.Instance, report.Tab, report.TabID, report.SuggestResend = "demo", "demo tab", "id", true
	report.Record("restarted", Refresh, nil, ReceiptConfirmed)
	if got := report.Notices(); len(got) != 1 || reflect.TypeOf(got[0]) != reflect.TypeFor[MembersRestarted]() {
		t.Fatalf("restart-only notices = %+v", got)
	}
	report.Record("added", Start, nil, ReceiptConfirmed)
	got := report.Notices()
	want := []OperationReport{
		MembersRestarted{Members: []string{"restarted"}},
		MembersAdded{Members: []string{"added"}, Tab: report.Tab, TabID: report.TabID},
		ResendSuggested{Instance: report.Instance},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("mixed placement notices = %+v", got)
	}
	report.SuggestResend = false
	if got := report.Notices(); len(got) != 2 || reflect.TypeOf(got[0]) != reflect.TypeFor[MembersRestarted]() || reflect.TypeOf(got[1]) != reflect.TypeFor[MembersAdded]() {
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
	if notice, ok := report.Notice(); !ok || !slices.Equal(notice.Members, []string{"second", "first"}) {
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
