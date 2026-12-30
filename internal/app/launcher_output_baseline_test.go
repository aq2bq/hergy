package app_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/display"
	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/staffing"
	launch "github.com/aq2bq/hergy/internal/staffing/rexadapter/launcher"
	"github.com/aq2bq/hergy/internal/words"
)

func TestRexStartupOutputAndStagesKeepTheirOrder(t *testing.T) {
	f := newRexLaunch(t, "lead")
	f.set(t, "status", "blocked")
	f.WithWaitClock(nil, func(time.Duration) { f.set(t, "status", "done") })
	if err := f.Boot("hergy up demo"); err != nil {
		t.Fatal(err)
	}
	pane, tab := f.paneOf("demo-lead"), f.tabID()
	want := i18n.Tf("launcher.startup_blocked", "demo-lead", i18n.Tf("launcher.tab_named", "demo", tab), pane, "claude") +
		i18n.Tf("launcher.startup_unblocked", "demo-lead") +
		i18n.Tf("launcher.submitted", "demo-lead", pane) +
		i18n.Tf("launcher.boot_complete", "demo", tab) +
		i18n.T("launcher.boot_submitted")
	if got := f.out.String(); got != want {
		t.Fatalf("startup output:\n%q\nwant:\n%q", got, want)
	}
	var stages []string
	for _, event := range f.events {
		if stage := display.StaffingStage(event.Stage); stage != "" {
			stages = append(stages, stage)
		}
	}
	wantStages := []string{
		i18n.T("progress.stage.creating_tab"), i18n.T("progress.stage.creating_panes"),
		i18n.Tf("progress.stage.starting", "demo-lead"), i18n.Tf("progress.stage.awaiting", "demo-lead"),
		i18n.Tf("progress.stage.awaiting", "demo-lead"), i18n.Tf("progress.stage.submitting", "demo-lead"),
	}
	if !slices.Equal(stages, wantStages) {
		t.Fatalf("startup stages = %q, want %q", stages, wantStages)
	}
}

func TestRexPlacementAndResendReportInOperationOrder(t *testing.T) {
	f := newRexLaunch(t, "lead")
	f.boot(t)
	lead, builder, helper := f.member("lead"), f.member("builder"), f.member("helper")
	if err := f.Refresh([]staffing.MemberStart{lead}, ""); err != nil {
		t.Fatal(err)
	}
	leadPane := f.paneOf("demo-lead")
	want := i18n.Tf("launcher.submitted", "demo-lead", leadPane) + i18n.Tf("launcher.refresh_restarted", "demo-lead")
	if got := f.out.String(); got != want {
		t.Fatalf("refresh output = %q, want %q", got, want)
	}
	f.out.Reset()
	f.starts = append(f.starts, builder)
	f.useLauncher(3000)
	f.WithoutNextHint()
	if err := f.ApplyPlacements([]staffing.MemberStart{builder}, "", nil); err != nil {
		t.Fatal(err)
	}
	builderPane := f.paneOf("demo-builder")
	want = i18n.Tf("launcher.submitted", "demo-builder", builderPane) +
		i18n.Tf("launcher.refresh_added", "demo-builder", i18n.Tf("launcher.tab_named", "demo", f.tabID()))
	if got := f.out.String(); got != want {
		t.Fatalf("apply placement output = %q, want %q", got, want)
	}
	f.out.Reset()
	if err := f.Reprompt([]staffing.MemberStart{builder, lead}, nil); err != nil {
		t.Fatal(err)
	}
	want = i18n.Tf("launcher.submitted", "demo-builder", builderPane) +
		i18n.Tf("launcher.submitted", "demo-lead", leadPane) +
		i18n.Tf("launcher.reprompt_submitted", "demo-builder, demo-lead")
	if got := f.out.String(); got != want {
		t.Fatalf("resend output = %q, want %q", got, want)
	}
	f.out.Reset()
	if err := f.hire(&helper); err != nil {
		t.Fatal(err)
	}
	want = i18n.Tf("launcher.submitted", "demo-helper", f.paneOf("demo-helper")) +
		i18n.Tf("launcher.hired", "demo-helper", f.tabID())
	if got := f.out.String(); got != want {
		t.Fatalf("hire output = %q, want %q", got, want)
	}
}

func TestRexDownOutputOrdersAbsencesAndCallerInPreviewAndExecution(t *testing.T) {
	f := newRexLaunch(t, "lead", "builder")
	f.boot(t)
	worker := f.member("helper")
	if err := f.hire(&worker); err != nil {
		t.Fatal(err)
	}
	workerID := f.paneOf("demo-helper")
	leadID, builderID := f.paneOf("demo-lead"), f.paneOf("demo-builder")
	order := launch.DownReportOrder{RosterFirst: true, Members: []name.Seen{
		name.Observe("demo-lead"), name.Observe("demo-absent"), name.Observe("demo-builder"),
	}}
	f.out.Reset()
	if _, err := f.Down(order, leadID, true); err != nil {
		t.Fatal(err)
	}
	want := i18n.Tf("down.would_skip", "demo-absent") +
		i18n.Tf("down.would_close", "demo-builder", builderID) +
		i18n.Tf("down.would_close_worker", "demo-helper", workerID) +
		i18n.Tf("down.would_close_self", "demo-lead", leadID) +
		i18n.Tf("down.dry_done", 3, 1)
	if got := f.out.String(); got != want {
		t.Fatalf("team down preview = %q, want %q", got, want)
	}
	f.out.Reset()
	tab := name.Observe("worker:demo/helper")
	if _, err := f.DownWorker(tab, workerID, true); err != nil {
		t.Fatal(err)
	}
	want = i18n.Tf("down.would_close_worker_self", "demo-helper", workerID) +
		i18n.Tf("down.would_close_tab", "demo-helper") + i18n.Tf("down.dry_done", 1, 0)
	if got := f.out.String(); got != want {
		t.Fatalf("worker down preview = %q, want %q", got, want)
	}
	f.out.Reset()
	if _, err := f.DownWorker(tab, "", false); err != nil {
		t.Fatal(err)
	}
	want = i18n.Tf("down.closing_worker", "demo-helper", workerID) +
		i18n.Tf("down.done", 1, 0)
	if got := f.out.String(); got != want {
		t.Fatalf("worker down output = %q, want %q", got, want)
	}
	f.out.Reset()
	if _, err := f.Down(order, leadID, false); err != nil {
		t.Fatal(err)
	}
	want = i18n.Tf("down.skipped", "demo-absent") +
		i18n.Tf("down.closing", "demo-builder", builderID) +
		i18n.Tf("down.closing_self", "demo-lead", leadID) +
		i18n.Tf("down.done", 2, 1)
	if got := f.out.String(); got != want {
		t.Fatalf("team down output = %q, want %q", got, want)
	}
}

func TestRexMixedPlacementReportsRestartsBeforeAdditionsAndHint(t *testing.T) {
	f := newRexLaunch(t, "lead")
	f.boot(t)
	lead, builder := f.member("lead"), f.member("builder")
	f.starts = append(f.starts, builder)
	f.useLauncher(3000)
	if err := f.ApplyPlacements([]staffing.MemberStart{builder, lead}, "", nil); err != nil {
		t.Fatal(err)
	}
	want := i18n.Tf("launcher.submitted", "demo-builder", f.paneOf("demo-builder")) +
		i18n.Tf("launcher.submitted", "demo-lead", f.paneOf("demo-lead")) +
		i18n.Tf("launcher.refresh_restarted", "demo-lead") +
		i18n.Tf("launcher.refresh_added", "demo-builder", i18n.Tf("launcher.tab_named", "demo", f.tabID())) +
		i18n.Tf("next", i18n.Tf("launcher.refresh_added_next", "demo")) + "\n"
	if got := f.out.String(); got != want {
		t.Fatalf("mixed placement output = %q, want %q", got, want)
	}
}

func TestRexRefreshRefusalListsMissingPanesInRequestOrder(t *testing.T) {
	f := newRexLaunch(t, "lead")
	f.boot(t)
	err := f.Refresh([]staffing.MemberStart{f.member("other"), f.member("lead"), f.member("builder")}, "")
	want := words.Errorf("refresh.no-pane", i18n.English, strings.Join([]string{"other", "builder"}, i18n.T("list.separator")))
	if err == nil || err.Error() != want.Error() || f.out.Len() != 0 {
		t.Fatalf("refresh error = %v, output = %q, want %v and no output", err, f.out.String(), want)
	}
}
