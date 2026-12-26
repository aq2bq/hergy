package turntaking

import (
	"testing"
	"time"
)

func TestJudgeActivityPrioritizesPermissionOutsideWorkAndRest(t *testing.T) {
	outside := &DisplayReading{OutsideHeld: true, From: "sender"}
	blocked := ActivityObservation{Label: "blocked", Blocked: true}
	working := ActivityObservation{Label: "working", Working: true}
	stopped := ActivityObservation{Label: "stopped", Stopped: true}
	for _, tc := range []struct {
		name    string
		turn    *DisplayReading
		members []ActivityObservation
		state   InstanceActivity
		label   string
	}{
		{"permission before outside and work", outside, []ActivityObservation{working, stopped, blocked}, WaitingAnswer, "blocked"},
		{"permission before work without an outside turn", nil, []ActivityObservation{working, blocked}, WaitingAnswer, "blocked"},
		{"outside before work and rest", outside, []ActivityObservation{stopped, working}, WaitingTurn, "sender"},
		{"work before rest", nil, []ActivityObservation{stopped, working}, TeamWorking, ""},
		{"rest when no one is working", nil, []ActivityObservation{stopped}, Stalled, "stopped"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := JudgeActivity(tc.turn, true, tc.members, time.Unix(100, 0))
			label, ok := got.Member()
			if got.State() != tc.state || label != tc.label || ok != (tc.label != "") {
				t.Fatalf("activity = %v, member = %q (%t), want %v and %q", got.State(), label, ok, tc.state, tc.label)
			}
		})
	}
}

func TestJudgeActivityChoosesGreatestSequenceAndKeepsFirstTie(t *testing.T) {
	for _, state := range []struct {
		name       string
		permission bool
		want       InstanceActivity
	}{
		{"blocked", true, WaitingAnswer},
		{"stopped", false, Stalled},
	} {
		t.Run(state.name, func(t *testing.T) {
			observe := func(label string, seq int) ActivityObservation {
				return ActivityObservation{Label: label, Sequence: seq, Blocked: state.permission, Stopped: !state.permission}
			}
			for _, tc := range []struct {
				name    string
				members []ActivityObservation
				want    string
			}{
				{"greatest sequence", []ActivityObservation{observe("old", 1), observe("newest", 3), observe("middle", 2)}, "newest"},
				{"first among equals", []ActivityObservation{observe("first", 4), observe("last", 4)}, "first"},
			} {
				t.Run(tc.name, func(t *testing.T) {
					got := JudgeActivity(nil, false, tc.members, time.Unix(100, 0))
					label, ok := got.Member()
					if got.State() != state.want || !ok || label != tc.want {
						t.Fatalf("activity = %v, member = %q (%t), want %v and %q", got.State(), label, ok, state.want, tc.want)
					}
				})
			}
		})
	}
}

func TestUndatedTeamReplyWaitUsesTheSendersObservedTime(t *testing.T) {
	now := time.Unix(100, 0)
	since := now.Add(-time.Minute)
	sender := ActivityObservation{Label: "studio-lead", Short: "lead", Stopped: true, Seen: true, SeenAt: since, Lower: true, Crew: true}
	reading := &DisplayReading{Holder: "@audit/writer", From: "lead"}
	got := JudgeActivity(reading, true, []ActivityObservation{sender}, now)
	if got.State() != WaitingForTeam || got.Team().String() != "@audit/writer" ||
		got.Timing() != (ActivityTiming{At: since, Elapsed: time.Minute, Known: true, Lower: true}) {
		t.Fatalf("team reply wait = %+v", got)
	}
	responses := got.Responses([]ActivityObservation{sender}, nil, true)
	if len(responses.Waiting) != 0 || responses.Stall != nil || got.HandedOver(sender) {
		t.Fatalf("team reply wait asks the human: %+v", responses)
	}
}
