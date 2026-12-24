package launcher

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/staffing"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/ops/teststate"

	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/ops/internal/host"
	observedname "github.com/aq2bq/hergy/internal/ops/internal/name"
	"github.com/aq2bq/hergy/internal/ops/internal/runningstate"
	"github.com/aq2bq/hergy/internal/ops/internal/sessionlog"
)

type rexLaunch struct {
	*Launcher
	team    name.TeamName
	project place.Project
	root    string
	events  []Event
	out     bytes.Buffer
	log     sessionlog.Log
}

func newRexLaunch(t *testing.T) *rexLaunch {
	t.Helper()
	if err := i18n.Init(); err != nil {
		t.Fatal(err)
	}
	root := teststate.RexLaunch(t)

	team, _ := name.NewTeamName("demo")
	project, err := place.NewProject(root)
	if err != nil {
		t.Fatal(err)
	}
	start, err := host.InSession(t.Context(), teststate.LaunchSession)
	if err != nil {
		t.Fatal(err)
	}
	store, err := runningstate.Open()
	if err != nil {
		t.Fatal(err)
	}
	f := &rexLaunch{team: team, root: root, project: project, log: sessionlog.At(filepath.Join(root, "history"))}
	f.set(t, "calls", "")
	members := []staffing.MemberStart{f.member("lead"), f.member("builder")}
	f.Launcher = OnBoot(members, team.Observation(), project, start, 3000, &f.out)
	f.Observe(func(e Event) { f.events = append(f.events, e) })
	now := time.Unix(10, 0)
	f.WithWaitClock(func() time.Time { return now }, func(wait time.Duration) { now = now.Add(wait) })
	definitionName, _ := name.ParseDefinitionName("template")
	run := sessionlog.Run{Team: team, Project: project}
	f.WithSessions(&sessionlog.Recorder{
		Log: f.log, Run: func() sessionlog.Run { return run }, Now: f.now,
		Report: func(err error) { t.Error(err) },
	})
	f.BeforeBoot(func(id, label string) (*host.Rex, error) {
		facts := runningstate.Launch{Definition: definitionName, Project: project, TeamYAML: project,
			Workspace: runningstate.Workspace{ID: id, Label: label}}
		bound, generation, err := start.Begin(store, team, facts, runningstate.Generation{})
		run.Generation = generation
		return bound, err
	})
	return f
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
	if !f.CreatedTeamTab() || f.WorkspaceID() != teststate.LaunchSession || f.WorkspaceLabel() != "launch-fixture" {
		t.Fatalf("launch placement = %+v", f.events)
	}
	if !slices.Equal(f.started, []string{"demo-lead", "demo-builder"}) {
		t.Fatalf("confirmed members = %v", f.started)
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
	if err := f.Reprompt(f.starts); err == nil {
		t.Fatal("reprompt accepted a working member")
	}
	if stopped, err := f.Stop(lead, ""); err != nil || !stopped {
		t.Fatalf("stop = %v, %v", stopped, err)
	}
	if err := f.Reprompt(f.starts); err != nil {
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
	workerLauncher := On(f.starts, f.team.Observation(), f.project, f.driver, 3000, &f.out).WithSessions(f.sessions)
	if err := workerLauncher.Hire(&worker, "Read the plan."); err != nil {
		t.Fatal(err)
	}
	label := observedname.Observe("worker:demo/helper")
	if count, err := workerLauncher.DownWorker(label, "", false); err != nil || count != 1 {
		t.Fatalf("worker down = %d, %v", count, err)
	}

	if count, err := f.Down(f.starts, fresh, true); err != nil || count != 3 {
		t.Fatalf("dry down = %d, %v", count, err)
	}
	if count, err := f.Down(f.starts, fresh, false); err != nil || count != 3 {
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
	f := newRexLaunch(t)
	f.starts = f.starts[:1]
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
	if !slices.Equal(waits, []time.Duration{startupWatchStep, startupSettleFor}) {
		t.Fatalf("startup waits = %v", waits)
	}
	if !slices.ContainsFunc(f.events, func(e Event) bool { return e.Waiting != nil && e.Waiting.Member == "demo-lead" }) {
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
	if !IsUndelivered(err) || len(f.started) != 0 {
		t.Fatalf("boot = %v, confirmed members = %v", err, f.started)
	}
	f.ReportFailure(&f.out)
	if !strings.Contains(f.out.String(), "demo-lead") {
		t.Fatalf("failure did not identify the member: %s", &f.out)
	}
}
