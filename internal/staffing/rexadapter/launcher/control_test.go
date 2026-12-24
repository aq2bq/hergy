package launcher

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/staffing"
	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"
)

type controlReading struct {
	status string
	err    error
}

type controlTerminal struct {
	Terminal
	t            *testing.T
	target       string
	readings     []controlReading
	interruptErr error
	promptErr    error
	calls        []string
}

func (r *controlTerminal) Lookup(target name.Target) (staffingrex.Agent, error) {
	r.record(target, "lookup")
	if len(r.readings) == 0 {
		r.t.Fatal("unexpected status lookup")
	}
	reading := r.readings[0]
	r.readings = r.readings[1:]
	return staffingrex.Agent{Status: reading.status, PaneID: "member-pane"}, reading.err
}

func (r *controlTerminal) Interrupt(target name.Target) error {
	r.record(target, "interrupt")
	return r.interruptErr
}

func (r *controlTerminal) Prompt(target name.Target, text i18n.AgentText) error {
	r.record(target, "prompt "+string(text))
	return r.promptErr
}

func (r *controlTerminal) record(target name.Target, action string) {
	r.t.Helper()
	if target.String() != r.target {
		r.t.Fatalf("%s target = %q, want %q", action, target, r.target)
	}
	r.calls = append(r.calls, action)
}

func newControlTest(t *testing.T) *staffing.MemberStart {
	t.Helper()
	if err := i18n.Init(); err != nil {
		t.Fatal(err)
	}
	team, _ := name.ParseTeamName("demo")
	short, _ := name.ParseMemberName("lead")
	member, _ := team.Member(short)
	return &staffing.MemberStart{Name: member}
}

func TestStopSucceedsWhenTheAgentIsNoLongerWorking(t *testing.T) {
	member := newControlTest(t)
	for _, after := range []controlReading{
		{status: "idle"}, {status: "done"}, {status: "blocked"},
		{status: "unknown"}, {status: "error"}, {}, {status: "new-rex-status"},
		{status: "gone", err: &staffingrex.Failure{Kind: staffingrex.Gone, Cause: errors.New("gone")}},
	} {
		label := after.status
		if label == "" {
			label = "absent status"
		}
		t.Run(label, func(t *testing.T) {
			var out bytes.Buffer
			driver := &controlTerminal{t: t, target: member.Name.String(), readings: []controlReading{{status: "working"}, {status: "working"}, after}}
			now := time.Unix(100, 0)
			l := On(nil, name.Seen{}, place.Project{}, driver, 0, &out).WithWaitClock(func() time.Time { return now }, func(step time.Duration) {
				driver.calls = append(driver.calls, step.String())
				now = now.Add(3 * time.Second)
			})
			stopped, err := l.Stop(member, "")
			if !stopped || err != nil || out.String() != "stopped demo-lead\n" {
				t.Fatalf("stop = %t, %v, output = %q", stopped, err, &out)
			}
			if calls := strings.Join(driver.calls, ", "); calls != "lookup, interrupt, lookup, 300ms, lookup" {
				t.Fatalf("calls = %s", calls)
			}
		})
	}
}

func TestStopPreservesRefusalsAndTerminalErrors(t *testing.T) {
	member := newControlTest(t)
	gone := &staffingrex.Failure{Kind: staffingrex.Gone, Cause: errors.New("agent gone")}
	readFailed := errors.New("read failed")
	interruptFailed := errors.New("interrupt failed")
	for _, tc := range []struct {
		label        string
		readings     []controlReading
		self         name.PaneID
		interruptErr error
		wantErr      error
		wantText     string
		wantCalls    string
	}{
		{label: "gone before interrupt", readings: []controlReading{{err: gone}}, wantErr: gone, wantCalls: "lookup"},
		{label: "own pane even when idle", readings: []controlReading{{status: "idle"}}, self: "member-pane",
			wantText: "demo-lead runs in your own pane; a member cannot stop itself. Run it from another pane, or as the human", wantCalls: "lookup"},
		{label: "not working", readings: []controlReading{{status: "new-rex-status"}},
			wantText: "demo-lead: status=\"new-rex-status\"; nothing to stop\n", wantCalls: "lookup"},
		{label: "interrupt failed", readings: []controlReading{{status: "working"}}, interruptErr: interruptFailed, wantErr: interruptFailed, wantCalls: "lookup, interrupt"},
		{label: "poll failed", readings: []controlReading{{status: "working"}, {err: readFailed}}, wantErr: readFailed, wantCalls: "lookup, interrupt, lookup"},
	} {
		t.Run(tc.label, func(t *testing.T) {
			var out bytes.Buffer
			driver := &controlTerminal{t: t, target: member.Name.String(), readings: tc.readings, interruptErr: tc.interruptErr}
			l := On(nil, name.Seen{}, place.Project{}, driver, 0, &out).WithWaitClock(nil, func(time.Duration) { t.Fatal("unexpected wait") })
			stopped, err := l.Stop(member, tc.self)
			if stopped || strings.Join(driver.calls, ", ") != tc.wantCalls {
				t.Fatalf("stop = %t, calls = %v", stopped, driver.calls)
			}
			if tc.self != "" {
				if err == nil || err.Error() != tc.wantText || out.Len() != 0 {
					t.Fatalf("stop = %v, output = %q", err, &out)
				}
			} else if err != tc.wantErr || out.String() != tc.wantText {
				t.Fatalf("stop = %v, output = %q", err, &out)
			}
		})
	}
}

func TestNudgeOnlyPromptsIdleOrDoneAndPreservesTerminalErrors(t *testing.T) {
	member := newControlTest(t)
	failure := errors.New("terminal failure")
	for _, tc := range []struct {
		label, status string
		readErr       error
		promptErr     error
		wantPrompt    bool
	}{
		{label: "idle", status: "idle", wantPrompt: true},
		{label: "done", status: "done", wantPrompt: true},
		{label: "working", status: "working"},
		{label: "permission", status: "blocked"},
		{label: "unknown", status: "new-rex-status"},
		{label: "lookup failure", readErr: failure},
		{label: "prompt failure", status: "idle", promptErr: failure, wantPrompt: true},
	} {
		t.Run(tc.label, func(t *testing.T) {
			var out bytes.Buffer
			driver := &controlTerminal{t: t, target: member.Name.String(), readings: []controlReading{{tc.status, tc.readErr}}, promptErr: tc.promptErr}
			l := On(nil, name.Seen{}, place.Project{}, driver, 0, &out)
			err := l.Nudge(member, "Continue.")
			wantCalls := "lookup"
			if tc.wantPrompt {
				wantCalls += ", prompt Continue."
			}
			if calls := strings.Join(driver.calls, ", "); calls != wantCalls {
				t.Fatalf("calls = %s, want %s", calls, wantCalls)
			}
			switch {
			case tc.readErr != nil || tc.promptErr != nil:
				if err != failure || out.Len() != 0 {
					t.Fatalf("nudge = %v, output = %q", err, &out)
				}
			case tc.wantPrompt:
				if err != nil || out.String() != "sent to demo-lead: Continue.\n" {
					t.Fatalf("nudge = %v, output = %q", err, &out)
				}
			default:
				want := fmt.Sprintf("demo-lead: status %q; a nudge is sent only when the agent is idle or done. Run it again then", tc.status)
				if err == nil || err.Error() != want || out.Len() != 0 {
					t.Fatalf("nudge = %v, output = %q", err, &out)
				}
			}
		})
	}
}
