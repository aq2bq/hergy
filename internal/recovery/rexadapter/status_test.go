package rexadapter

import (
	"reflect"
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
		kind     recovery.PhaseState
		reason   recovery.Reason
		deadline time.Duration
		detail   bool
		later    recovery.PhaseState
		laterOn  recovery.Reason
	}{
		{"idle", recovery.SettledPhase{}, "", 0, false, recovery.SettledPhase{}, ""},
		{"done", recovery.SettledPhase{}, "", 0, false, recovery.SettledPhase{}, ""},
		{"working", recovery.SettledPhase{}, "", 0, false, recovery.SettledPhase{}, ""},
		{"blocked", recovery.WaitingPhase{}, recovery.Question, 0, false, recovery.WaitingPhase{}, recovery.Question},
		{"", recovery.CheckingPhase{}, "", time.Second, true, recovery.NeedsPersonPhase{}, recovery.CannotTellIdle},
		{"error", recovery.CheckingPhase{}, "", recovery.ReportGrace, false, recovery.NeedsPersonPhase{}, recovery.CannotTellIdle},
		{"future-status", recovery.CheckingPhase{}, "", recovery.ReportGrace, false, recovery.NeedsPersonPhase{}, recovery.CannotTellIdle},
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
			if reflect.TypeOf(p.State) != reflect.TypeOf(tc.kind) || p.On != tc.reason {
				t.Fatalf("phase = %s (%s), want %s (%s)", recoveryPhaseName(p.State), p.On, recoveryPhaseName(tc.kind), tc.reason)
			}
			if tc.kind == (recovery.SettledPhase{}) && p.State.(recovery.SettledPhase).Outcome != recovery.Restored {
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
			if _, show := view.StatusFor(member, o.Report); show != (tc.kind != recovery.SettledPhase{}) {
				t.Fatalf("status visibility = %t for phase %s", show, recoveryPhaseName(tc.kind))
			}
			r.Step(generation, "after", at.Add(recovery.ReportGrace), observations)
			p = r.Members[member]
			if reflect.TypeOf(p.State) != reflect.TypeOf(tc.later) || p.On != tc.laterOn {
				t.Fatalf("phase at report deadline = %s (%s), want %s (%s)", recoveryPhaseName(p.State), p.On, recoveryPhaseName(tc.later), tc.laterOn)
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
				member: {State: recovery.RestartingPhase{AwaitingReport: agent}, Since: at, Previous: "old", Try: 1},
			}}
			o := recovery.Observation{Agent: agent, Presence: recovery.Live, Report: ReadinessReport(rexclient.ParseStatus(tc.raw))}
			r.Step(generation, "server", at, []recovery.Observation{o})
			p := r.Members[member]
			if tc.ready {
				if !hasRecoveryPhase[recovery.SettledPhase](p) || p.State.(recovery.SettledPhase).Outcome != recovery.Recovered {
					t.Fatalf("ready replacement = %+v, want settled and recovered", p)
				}
			} else if !hasRecoveryPhase[recovery.RestartingPhase](p) || p.State.(recovery.RestartingPhase).AwaitingReport != agent {
				t.Fatalf("replacement without a ready report = %+v, want to keep waiting", p)
			}
		})
	}
}

func hasRecoveryPhase[T recovery.PhaseState](p recovery.Phase) bool {
	_, ok := p.State.(T)
	return ok
}

func recoveryPhaseName(state recovery.PhaseState) string {
	switch phase := state.(type) {
	case recovery.SettledPhase:
		return "settled"
	case recovery.EndedPhase:
		return "ended"
	case recovery.CheckingPhase:
		return "checking"
	case recovery.WaitingPhase:
		return "waiting"
	case recovery.RestartingPhase:
		return "restarting"
	case recovery.NeedsPersonPhase:
		return "needs-person"
	case recovery.UnknownPhase:
		return phase.Name
	case nil:
		return ""
	}
	return ""
}
