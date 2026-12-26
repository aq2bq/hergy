package rexadapter

import (
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/recovery"
	"github.com/aq2bq/hergy/internal/rexclient"
	"github.com/aq2bq/hergy/internal/staffing"
)

func TestRexStatusKeepsRecoveryReadinessAndReviewSchedule(t *testing.T) {
	const generation = "generation"
	const member = "demo-lead"
	at := time.Unix(1000, 0)
	agent := staffing.AgentRef{Member: staffing.MemberRef{Launch: generation, Name: member}, ID: "invocation", Pane: "pane"}
	for _, tc := range []struct {
		raw      string
		kind     recovery.Kind
		reason   recovery.Reason
		deadline time.Duration
		detail   bool
		later    recovery.Kind
		laterOn  recovery.Reason
	}{
		{"idle", recovery.Settled, "", 0, false, recovery.Settled, ""},
		{"done", recovery.Settled, "", 0, false, recovery.Settled, ""},
		{"working", recovery.Settled, "", 0, false, recovery.Settled, ""},
		{"blocked", recovery.Waiting, recovery.Question, 0, false, recovery.Waiting, recovery.Question},
		{"", recovery.Checking, "", time.Second, true, recovery.NeedsPerson, recovery.CannotTellIdle},
		{"error", recovery.Checking, "", recovery.ReportGrace, false, recovery.NeedsPerson, recovery.CannotTellIdle},
		{"future-status", recovery.Checking, "", recovery.ReportGrace, false, recovery.NeedsPerson, recovery.CannotTellIdle},
	} {
		t.Run(tc.raw, func(t *testing.T) {
			o := recovery.Observation{Agent: agent, Presence: recovery.Live, Report: ReadinessReport(rexclient.ParseStatus(tc.raw))}
			observations := []recovery.Observation{o}
			r := recovery.Record{Generation: generation, Instance: "before", Members: map[string]recovery.Phase{
				member: {State: recovery.SettledPhase{}, Agent: agent},
			}}
			if got := r.NeedsLivePane(generation, "after", o); got != tc.detail {
				t.Fatalf("needs detailed pane read = %t, want %t", got, tc.detail)
			}
			r.Step(generation, "after", at, observations)
			p := r.Members[member]
			if p.Kind() != tc.kind || p.Reason() != tc.reason {
				t.Fatalf("phase = %s (%s), want %s (%s)", p.Kind(), p.Reason(), tc.kind, tc.reason)
			}
			if tc.kind == recovery.Settled && p.State.(recovery.SettledPhase).Outcome != recovery.Restored {
				t.Fatalf("ready invocation produced outcome %q, want restored", p.State.(recovery.SettledPhase).Outcome)
			}
			var deadline time.Time
			if tc.deadline != 0 {
				deadline = at.Add(tc.deadline)
			}
			if got := r.NextReview(observations, at); !got.Equal(deadline) {
				t.Fatalf("next review = %v, want %v", got, deadline)
			}
			view := recovery.Record{Members: map[string]recovery.Phase{member: {State: recovery.CheckingPhase{}}}}
			if _, show := view.StatusFor(member, o.Report); show != (tc.kind != recovery.Settled) {
				t.Fatalf("status visibility = %t for phase %s", show, tc.kind)
			}
			r.Step(generation, "after", at.Add(recovery.ReportGrace), observations)
			p = r.Members[member]
			if p.Kind() != tc.later || p.Reason() != tc.laterOn {
				t.Fatalf("phase at report deadline = %s (%s), want %s (%s)", p.Kind(), p.Reason(), tc.later, tc.laterOn)
			}
		})
	}
}

func TestRexStatusSettlesAReplacementOnlyAfterAReadyReport(t *testing.T) {
	const generation = "generation"
	const member = "demo-lead"
	at := time.Unix(1000, 0)
	agent := staffing.AgentRef{Member: staffing.MemberRef{Launch: generation, Name: member}, ID: "replacement", Pane: "pane"}
	for _, tc := range []struct {
		raw   string
		ready bool
	}{
		{"working", true}, {"done", true}, {"idle", true},
		{"blocked", false}, {"", false}, {"error", false}, {"future-status", false},
	} {
		t.Run(tc.raw, func(t *testing.T) {
			r := recovery.Record{Generation: generation, Instance: "server", Members: map[string]recovery.Phase{
				member: {State: recovery.RestartingPhase{Since: at, Previous: "old", AwaitingReport: agent}, Attempts: recovery.Attempts{Try: 1}},
			}}
			o := recovery.Observation{Agent: agent, Presence: recovery.Live, Report: ReadinessReport(rexclient.ParseStatus(tc.raw))}
			r.Step(generation, "server", at, []recovery.Observation{o})
			p := r.Members[member]
			if tc.ready {
				if p.Kind() != recovery.Settled || p.State.(recovery.SettledPhase).Outcome != recovery.Recovered {
					t.Fatalf("ready replacement = %+v, want settled and recovered", p)
				}
			} else if p.Kind() != recovery.Restarting || p.State.(recovery.RestartingPhase).AwaitingReport != agent {
				t.Fatalf("replacement without a ready report = %+v, want to keep waiting", p)
			}
		})
	}
}
