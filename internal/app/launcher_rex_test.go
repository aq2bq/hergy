package app_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	launch "github.com/aq2bq/hergy/internal/staffing/rexadapter/launcher"

	"github.com/aq2bq/hergy/internal/app"
	"github.com/aq2bq/hergy/internal/display"
	"github.com/aq2bq/hergy/internal/staffing"

	"github.com/aq2bq/hergy/internal/app/teststate"
	"github.com/aq2bq/hergy/internal/domain/agentkind"

	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter/rexdriver"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
	"github.com/aq2bq/hergy/internal/turntaking"
	turnrex "github.com/aq2bq/hergy/internal/turntaking/rexadapter"

	"github.com/aq2bq/hergy/internal/staffing/statefile/sessionlog"
)

type rexLaunch struct {
	*launch.Launcher
	team     name.InstanceName
	project  place.Project
	root     string
	events   []launch.Event
	out      bytes.Buffer
	lastDown staffing.DownExecution
	log      sessionlog.Log
	driver   *launchRex
	starts   []staffing.MemberStart
	panes    map[string]name.PaneID
	now      func() time.Time
	pause    func(time.Duration)
	sessions *sessionlog.Recorder
}

type launchRex struct {
	*rexdriver.Rex
	createdTab string
}

func (r *launchRex) OpenTab(workspace, label string, member *staffing.MemberStart, hire *staffing.Hire, onTab func(string)) (name.PaneID, error) {
	return r.Rex.OpenTab(workspace, label, member, hire, func(id string) {
		r.createdTab = id
		onTab(id)
	})
}

func newRexLaunch(t *testing.T, members ...string) *rexLaunch {
	t.Helper()
	if err := i18n.Init(); err != nil {
		t.Fatal(err)
	}
	root := teststate.RexLaunch(t)

	team, _ := name.NewInstanceName("demo")
	project, err := place.NewProject(root)
	if err != nil {
		t.Fatal(err)
	}
	start, err := rexdriver.InSession(t.Context(), teststate.LaunchSession)
	if err != nil {
		t.Fatal(err)
	}
	store, err := staffingfile.Open()
	if err != nil {
		t.Fatal(err)
	}
	f := &rexLaunch{team: team, root: root, project: project, log: sessionlog.At(filepath.Join(root, "history"))}
	f.set(t, "calls", "")
	if len(members) == 0 {
		members = []string{"lead", "builder"}
	}
	for _, member := range members {
		f.starts = append(f.starts, f.member(member))
	}
	f.panes = make(map[string]name.PaneID)
	f.Launcher = launch.OnBoot(f.starts, team.Observation(), project, start, 3000, launch.PromptRecording{Command: "up"})
	f.Observe(func(e launch.Event) { f.events = append(f.events, e) })
	now := time.Unix(10, 0)
	f.WithWaitClock(func() time.Time { return now }, func(wait time.Duration) { now = now.Add(wait) })
	templateName, _ := name.ParseTemplateName("template")
	run := sessionlog.Run{Instance: team, Project: project}
	f.sessions = &sessionlog.Recorder{
		Log: f.log, Run: func() sessionlog.Run { return run }, Now: func() time.Time { return f.now() },
		Report: func(err error) { t.Error(err) },
	}
	f.WithSessions(f.sessions)
	f.BeforeBoot(func(id, label string) (launch.Terminal, error) {
		facts := staffingfile.LaunchInputs{Template: templateName, Project: project, TeamYAML: project,
			Workspace: staffingfile.Workspace{ID: id, Label: label}}
		bound, generation, err := start.Begin(store, team, facts, "", staffing.LaunchDown{})
		run.Generation = generation
		if err != nil {
			return nil, err
		}
		f.driver = &launchRex{Rex: bound}
		return f.driver, nil
	})
	return f
}

func (f *rexLaunch) Nudge(member *staffing.MemberStart, text i18n.AgentText) error {
	return turnrex.Nudge(f.driver, member.Name, text, &f.out)
}

func (f *rexLaunch) Stop(member *staffing.MemberStart, selfPane name.PaneID) (bool, error) {
	action, err := turnrex.Stop(f.driver, member.Name, selfPane, &f.out, f.now, f.pause)
	return action == turntaking.StopNoLongerWorking, err
}

func (f *rexLaunch) hire(worker *staffing.MemberStart) error {
	return f.Hire(worker, "review", f.now)
}

func (f *rexLaunch) paneOf(member string) name.PaneID { return f.panes[member] }

func (f *rexLaunch) tabID() string {
	if f.driver == nil {
		return ""
	}
	return f.driver.createdTab
}

func (f *rexLaunch) Observe(observe func(launch.Event)) {
	f.Launcher.Observe(func(e launch.Event) {
		if e.Report != nil {
			f.writeReport(e)
			return
		}
		if e.Member != "" && e.Pane != "" {
			f.panes[e.Member] = e.Pane
		}
		observe(e)
	})
}

func (f *rexLaunch) writeReport(e launch.Event) {
	f.out.WriteString(display.StaffingReport(e.Report))
}

func (f *rexLaunch) Boot(up string) error {
	return display.StaffingError(f.Launcher.Boot(up))
}

func (f *rexLaunch) Refresh(members []staffing.MemberStart, self name.PaneID) error {
	return display.StaffingError(f.Launcher.Refresh(members, self))
}

func (f *rexLaunch) Down(order launch.DownReportOrder, self name.PaneID, dry bool) (staffing.DownExecution, error) {
	result, err := f.Launcher.Down(order, self, dry)
	f.lastDown = result
	return result, display.StaffingError(err)
}

func (f *rexLaunch) DownWorker(label name.Seen, self name.PaneID, dry bool) (int, error) {
	result, err := f.Launcher.DownWorker(label, self, dry, staffing.Down{})
	return result.Counts().Total(), display.StaffingError(err)
}

func (f *rexLaunch) WithWaitClock(now func() time.Time, pause func(time.Duration)) {
	if now != nil {
		f.now = now
	}
	if pause != nil {
		f.pause = pause
	}
	f.Launcher.WithWaitClock(now, pause)
}

func (f *rexLaunch) on(ms int) *launch.Launcher {
	return launch.On(f.starts, f.team.Observation(), f.project, f.driver, ms, launch.PromptRecording{Command: "fixture"})
}

func (f *rexLaunch) useLauncher(ms int) {
	f.Launcher = f.on(ms)
	f.WithWaitClock(f.now, f.pause)
	f.WithSessions(f.sessions)
	f.Observe(func(e launch.Event) { f.events = append(f.events, e) })
}

func (f *rexLaunch) waitingLine() string {
	var failure, interrupted bytes.Buffer
	app.WriteMemberProgressForTest(&failure, f.Launcher, false)
	app.WriteMemberProgressForTest(&interrupted, f.Launcher, true)
	return strings.TrimPrefix(interrupted.String(), failure.String())
}

func (f *rexLaunch) confirmed() []string {
	return f.Failure(errors.New("read confirmed members")).Started
}

func (f *rexLaunch) member(short string) staffing.MemberStart {
	member, _ := name.ParseMemberName(short)
	agent, _ := f.team.Member(member)
	return staffing.MemberStart{Name: agent, Short: member.Short(), Kind: agentkind.FromProfile("claude"), Cwd: f.project.String(), Prompt: "Read the plan."}
}

func (f *rexLaunch) set(t *testing.T, file, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(f.root, file), []byte(text+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func (f *rexLaunch) trace(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(f.root, "calls"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func (f *rexLaunch) boot(t *testing.T) {
	t.Helper()
	if err := f.Boot("hergy up demo"); err != nil {
		t.Fatal(err)
	}
	f.out.Reset()
	f.set(t, "calls", "")
}

func (f *rexLaunch) remove(t *testing.T, file string) {
	t.Helper()
	if err := os.Remove(filepath.Join(f.root, file)); err != nil {
		t.Fatal(err)
	}
}

func TestRexTeamLaunchHireRefreshAndDown(t *testing.T) {
	f := newRexLaunch(t)
	f.WithWatcher([]string{"watcher-probe"})
	if err := f.Boot("hergy up demo"); err != nil {
		t.Fatal(err)
	}
	if !f.CreatedInstanceTab() || f.WorkspaceID() != teststate.LaunchSession || f.WorkspaceLabel() != "launch-fixture" {
		t.Fatalf("launch placement = %+v", f.events)
	}
	if !slices.Equal(f.confirmed(), []string{"demo-lead", "demo-builder"}) {
		t.Fatalf("confirmed members = %v", f.confirmed())
	}
	lead := &f.starts[0]
	old := f.paneOf(lead.Name.String())
	if err := f.Focus(lead); err != nil {
		t.Fatal(err)
	}
	if err := f.Nudge(lead, "Continue."); err != nil {
		t.Fatal(err)
	}
	f.set(t, "status", "working")
	if err := f.Reprompt(f.starts, nil); err == nil {
		t.Fatal("reprompt accepted a working member")
	}
	if stopped, err := f.Stop(lead, ""); err != nil || !stopped {
		t.Fatalf("stop = %v, %v", stopped, err)
	}
	if err := f.Reprompt(f.starts, nil); err != nil {
		t.Fatal(err)
	}
	if err := f.Refresh(f.starts[:1], ""); err != nil {
		t.Fatal(err)
	}
	fresh := f.paneOf(lead.Name.String())
	if fresh == "" || fresh == old {
		t.Fatalf("refresh did not replace pane %s: %s", old, fresh)
	}
	if _, err := os.Stat(filepath.Join(f.root, old.String())); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("old pane survived refresh: %v", err)
	}

	worker := f.member("helper")
	worker.From, _ = name.ParseMemberName("lead")
	worker.Purpose = "review"
	workerLauncher := f.on(3000)
	workerLauncher.WithSessions(f.sessions)
	workerLauncher.Observe(f.writeReport)
	if err := workerLauncher.Hire(&worker, "Read the plan.", f.now); err != nil {
		t.Fatal(err)
	}
	label := name.Observe("worker:demo/helper")
	if result, err := workerLauncher.DownWorker(label, "", false, staffing.Down{}); err != nil || result.Counts().Total() != 1 {
		t.Fatalf("worker down = %+v, %v", result, err)
	}

	if count, err := f.downFromTemplate(f.starts, fresh, true); err != nil || count != 3 {
		t.Fatalf("dry down = %d, %v", count, err)
	}
	if count, err := f.downFromTemplate(f.starts, fresh, false); err != nil || count != 3 {
		t.Fatalf("down = %d, %v, output = %s", count, err, &f.out)
	}
	calls := strings.FieldsFunc(f.trace(t), func(r rune) bool { return r == '\n' })
	if last := calls[len(calls)-1]; last != "close "+fresh.String() {
		t.Fatalf("the caller pane was not closed last: %v", calls)
	}
	records, err := f.log.Read(f.team)
	if err != nil || !slices.ContainsFunc(records, func(r sessionlog.Record) bool {
		return r.Phase == sessionlog.Closing && r.Pane == fresh
	}) {
		t.Fatalf("replacement's close not recorded: %v, %v", records, err)
	}
}

func TestRexStartupDoesNotSendUntilTheMemberIsReady(t *testing.T) {
	f := newRexLaunch(t, "lead")
	f.set(t, "status", "blocked")
	var waits []time.Duration
	f.WithWaitClock(nil, func(duration time.Duration) {
		waits = append(waits, duration)
		if strings.Contains(f.trace(t), "prompt") {
			t.Fatal("bootstrap sent before startup settled")
		}
		f.set(t, "status", "idle")
	})
	if err := f.Boot("hergy up demo"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(waits, []time.Duration{200 * time.Millisecond, time.Second}) {
		t.Fatalf("startup waits = %v", waits)
	}
	if !slices.ContainsFunc(f.events, func(e launch.Event) bool { return e.Waiting != nil && e.Waiting.Member == "demo-lead" }) {
		t.Fatalf("startup question missing: %+v", f.events)
	}
	if !strings.Contains(f.trace(t), "prompt") {
		t.Fatal("bootstrap was not sent after startup settled")
	}
}

func TestRexBootstrapCanBeSubmittedWithoutReceipt(t *testing.T) {
	f := newRexLaunch(t)
	f.set(t, "receipt", "unconfirmed")
	err := f.Boot("hergy up demo")
	if !launch.IsUndelivered(err) || len(f.confirmed()) != 0 {
		t.Fatalf("boot = %v, confirmed members = %v", err, f.confirmed())
	}
	app.WriteMemberProgressForTest(&f.out, f.Launcher, false)
	if !strings.Contains(f.out.String(), "demo-lead") {
		t.Fatalf("failure did not identify the member: %s", &f.out)
	}
}
