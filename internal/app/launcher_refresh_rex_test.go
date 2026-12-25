package app_test

import (
	"slices"
	"strings"
	"testing"

	launch "github.com/aq2bq/hergy/internal/staffing/rexadapter/launcher"

	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"
	"github.com/aq2bq/hergy/internal/words"

	"github.com/aq2bq/hergy/internal/app/teststate"
)

const exitedRexProcess = `{"last_exit":{"exit_code":0}}`

func TestRexRefreshChecksEveryMemberBeforeReplacingAny(t *testing.T) {
	for _, tc := range []struct {
		name    string
		rule    words.RuleID
		process string
		status  string
		self    bool
	}{
		{name: "working", status: "working", rule: "refresh.state"},
		{name: "own working pane", status: "working", self: true, rule: "refresh.state"},
		{name: "busy", rule: "refresh.busy-pane", process: `{"foreground":{"pid":91,"name":"editor"},"last_exit":{"exit_code":0}}`},
		{name: "own pane", self: true, rule: "refresh.own-pane"},
		{name: "own busy pane", self: true, rule: "refresh.own-pane", process: `{"foreground":{"pid":91,"name":"editor"},"last_exit":{"exit_code":0}}`},
		{name: "own exited pane", self: true, rule: "refresh.own-pane", process: exitedRexProcess},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newRexLaunch(t)
			f.boot(t)
			if tc.process != "" {
				f.set(t, f.paneOf("demo-builder").String()+".process", tc.process)
			}
			if tc.status != "" {
				f.set(t, f.paneOf("demo-builder").String()+".status", teststate.LaunchStatus(tc.status))
			}
			var self name.PaneID
			if tc.self {
				self = f.paneOf("demo-builder")
			}
			args := []any{"demo-builder"}
			switch tc.rule {
			case "refresh.state":
				args = append(args, tc.status)
			case "refresh.busy-pane":
				args = append(args, f.paneOf("demo-builder"))
			}
			want := words.Errorf(tc.rule, i18n.English, args...).Error()
			_, dryErr := f.RefreshDry(f.starts, self)
			refreshErr := f.Refresh(f.starts, self)
			applyErr := f.ApplyPlacements(f.starts, self)
			for op, err := range map[string]error{"dry refresh": dryErr, "refresh": refreshErr, "apply": applyErr} {
				if err == nil || err.Error() != want {
					t.Errorf("%s = %v, want %q", op, err, want)
				}
			}
			if got := strings.TrimSpace(f.trace(t)); got != "" {
				t.Fatalf("changed Rex after refusal: %s", got)
			}
		})
	}
}

func TestRexRefreshRechecksTheLiveMemberBeforeReplacing(t *testing.T) {
	f := newRexLaunch(t)
	f.boot(t)
	f.Observe(func(event launch.Event) {
		if event.Member == "demo-builder" && event.Pane != "" {
			f.set(t, f.paneOf("demo-lead").String()+".status", teststate.LaunchStatus("working"))
		}
	})
	err := f.Refresh(f.starts, "")
	if err == nil || !strings.Contains(err.Error(), "demo-lead") || strings.TrimSpace(f.trace(t)) != "" {
		t.Fatalf("refresh = %v, trace = %s", err, f.trace(t))
	}
}

func TestRexRefreshAcceptsExitedMemberAndReplacesInOrder(t *testing.T) {
	f := newRexLaunch(t)
	f.boot(t)
	lead := f.paneOf("demo-lead")
	f.set(t, f.paneOf("demo-lead").String()+".process", exitedRexProcess)
	if plan, err := f.RefreshDry(f.starts[:1], ""); err != nil || len(plan.Members) != 0 || strings.TrimSpace(f.trace(t)) != "" {
		t.Fatalf("dry = %+v, %v, trace = %s", plan, err, f.trace(t))
	}
	if err := f.Refresh(f.starts[:1], ""); err != nil {
		t.Fatal(err)
	}
	if got := strings.Fields(strings.TrimSpace(f.trace(t))); !slices.Equal(got, []string{"run", "demo-lead", f.tabID(), lead.String(), "close", lead.String(), "prompt", "demo-lead"}) {
		t.Fatalf("refresh placement and bootstrap: %s", f.trace(t))
	}
	if fresh := f.paneOf("demo-lead"); fresh == lead || fresh == "" || !strings.Contains(f.out.String(), strings.TrimSpace(i18n.Tf("launcher.refresh_restarted", "demo-lead"))) {
		t.Fatalf("refresh pane = %s, output = %s", fresh, &f.out)
	}
}

func TestRexRefreshOrRepromptContinuesOnlyAfterMissingReceipt(t *testing.T) {
	for _, op := range []string{"refresh", "reprompt"} {
		for _, accepted := range []bool{true, false} {
			label := "refused"
			if accepted {
				label = "missing receipt"
			}
			t.Run(op+"/"+label, func(t *testing.T) {
				f := newRexLaunch(t)
				f.boot(t)
				f.Launcher = launch.On(f.starts, f.team.Observation(), f.project, f.driver, 3000).Observe(f.writeReport)
				marker := "fail-prompt-demo-lead"
				if accepted {
					marker = "no-receipt-demo-lead"
				}
				f.set(t, marker, "")
				var err error
				switch op {
				case "refresh":
					err = f.Refresh(f.starts, "")
				default:
					err = f.Reprompt(f.starts, nil)
				}
				trace := f.trace(t)
				if err == nil || launch.IsUndelivered(err) != accepted || f.Received("demo-lead") ||
					!strings.Contains(trace, "prompt demo-lead") || strings.Contains(trace, "prompt demo-builder") != accepted {
					t.Fatalf("operation = %v, received = %v, trace = %s", err, f.Received("demo-lead"), trace)
				}
				if !accepted && f.Received("demo-builder") {
					t.Fatal("reported an untouched member as freshly received")
				}
			})
		}
	}
}

func TestRexRepromptStopsIfMemberStartsWorkingAfterPreflight(t *testing.T) {
	f := newRexLaunch(t)
	f.boot(t)
	f.Observe(func(event launch.Event) {
		if event.Member == "demo-builder" && event.Pane != "" {
			f.set(t, f.paneOf("demo-lead").String()+".status", teststate.LaunchStatus("working"))
		}
	})
	if err := f.Reprompt(f.starts, nil); err == nil || strings.TrimSpace(f.trace(t)) != "" {
		t.Fatalf("reprompt = %v, trace = %s", err, f.trace(t))
	}
}

func TestRexNudgeAndStopRefuseOwnOrUnavailableTargets(t *testing.T) {
	f := newRexLaunch(t)
	f.boot(t)
	lead := &f.starts[0]
	missing := f.member("missing")
	if err := f.Nudge(&missing, "continue"); !staffingrex.Is(err, staffingrex.Gone) {
		t.Fatalf("nudge missing = %v", err)
	}
	if stopped, err := f.Stop(&missing, ""); stopped || !staffingrex.Is(err, staffingrex.Gone) {
		t.Fatalf("stop missing = %v, %v", stopped, err)
	}
	if stopped, err := f.Stop(lead, f.paneOf(lead.Name.String())); stopped || err == nil {
		t.Fatalf("stop self = %v, %v", stopped, err)
	}
	if stopped, err := f.Stop(lead, ""); stopped || err != nil {
		t.Fatalf("stop idle = %v, %v", stopped, err)
	}
	if strings.TrimSpace(f.trace(t)) != "" {
		t.Fatalf("unexpected writes: %s", f.trace(t))
	}
}

func TestRexRepromptChangesNoPanes(t *testing.T) {
	f := newRexLaunch(t)
	f.boot(t)
	if err := f.Reprompt(f.starts, nil); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(f.trace(t)); got != "prompt demo-lead\nprompt demo-builder" ||
		!strings.Contains(f.out.String(), i18n.Tf("launcher.reprompt_submitted", "demo-lead, demo-builder")) {
		t.Fatalf("reprompt = %s, trace = %s", &f.out, got)
	}
}

func TestRexRefreshKeepsThePriorPaneWhenReplacementFails(t *testing.T) {
	f := newRexLaunch(t)
	f.boot(t)
	old := f.paneOf("demo-lead")
	f.set(t, "fail-run", "demo-lead")
	if err := f.Refresh(f.starts[:1], ""); err == nil {
		t.Fatal("refresh succeeded after Rex rejected the replacement")
	}
	if got := strings.TrimSpace(f.trace(t)); got != "run demo-lead "+f.tabID()+" "+old.String() {
		t.Fatalf("refresh trace = %s", got)
	}
	if agent, err := f.driver.Lookup(f.starts[0].Name); err != nil || agent.PaneID != old {
		t.Fatalf("previous agent = %+v, %v", agent, err)
	}
}

func TestRexControlOperationsPropagateRexFailures(t *testing.T) {
	f := newRexLaunch(t)
	f.boot(t)
	lead := &f.starts[0]
	f.set(t, "fail-focus", "yes")
	if err := f.Focus(lead); err == nil {
		t.Fatal("focus succeeded after Rex rejected it")
	}
	f.set(t, "fail-prompt-demo-lead", "yes")
	if err := f.Nudge(lead, "continue"); err == nil {
		t.Fatal("nudge succeeded after Rex rejected it")
	}
	f.set(t, "status", "blocked")
	f.set(t, "calls", "")
	if err := f.Nudge(lead, "continue"); err == nil || strings.TrimSpace(f.trace(t)) != "" {
		t.Fatalf("nudge to blocked member = %v, trace = %s", err, f.trace(t))
	}
	f.set(t, "status", "working")
	f.set(t, "fail-interrupt", "yes")
	if stopped, err := f.Stop(lead, ""); stopped || err == nil {
		t.Fatalf("refused interruption = %v, %v", stopped, err)
	}
	f.remove(t, "fail-interrupt")
	f.set(t, "exit-on-interrupt", "yes")
	f.set(t, "calls", "")
	if stopped, err := f.Stop(lead, ""); !stopped || err != nil ||
		strings.TrimSpace(f.trace(t)) != "interrupt "+f.paneOf(lead.Name.String()).String() {
		t.Fatalf("stop after agent exited = %v, %v, trace = %s", stopped, err, f.trace(t))
	}
}

func TestRexRepromptAndRefreshPropagateMissingObservation(t *testing.T) {
	f := newRexLaunch(t)
	f.boot(t)
	f.set(t, "fail-view", "yes")
	for _, err := range []error{f.Reprompt(f.starts, nil), f.Refresh(f.starts, "")} {
		if err == nil || !strings.Contains(err.Error(), "session.view") || strings.TrimSpace(f.trace(t)) != "" {
			t.Fatalf("operation = %v, trace = %s", err, f.trace(t))
		}
	}
}
