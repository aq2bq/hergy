package turntaking

import (
	"slices"
	"testing"
	"time"
)

func TestWaitingMembersCountsOnlyMembersWaitingForHuman(t *testing.T) {
	permission := ActivityPane{Member: "permission", Agent: "demo-permission", Pane: "permission-pane"}
	sender := ActivityPane{Member: "sender", Agent: "demo-sender", Pane: "sender-pane"}
	worker := ActivityPane{Member: "demo-worker", Agent: "demo-worker", Pane: "worker-pane"}
	active := ActivityPane{Member: "active", Agent: "demo-active", Pane: "active-pane"}
	absent := ActivityPane{Member: "absent"}
	now := time.Unix(1000, 0)
	members := []ActivityObservation{
		{Crew: true, Pane: sender, Label: "sender", Stopped: true},
		{Crew: true, Pane: permission, Label: "permission", Blocked: true},
		{Crew: true, Pane: active, Label: "active", Working: true},
		{Crew: true, Pane: absent, Label: "absent"},
		{Pane: worker, Label: "demo-worker", Short: "worker", Blocked: true},
	}
	panes := []ActivityPane{
		{Member: "permission", Agent: "demo-older-permission", Pane: "previous-pane"},
		sender, permission, worker, active, absent,
	}
	turn := &DisplayReading{OutsideHeld: true, From: "sender"}
	responses := JudgeActivity(turn, true, members, now).Responses(members, panes, true)
	if want := []HumanResponse{{ActivityPane: permission, Question: PermissionQuestion}}; !slices.Equal(responses.Waiting, want) {
		t.Fatalf("permission targets = %+v, want %+v", responses.Waiting, want)
	}
	if responses.Primary.Question != PermissionQuestion || responses.Primary.Pane != "previous-pane" {
		t.Fatalf("priority question = %+v", responses.Primary)
	}
	if got, ok := responses.Focus("demo-active"); !ok || got != active {
		t.Fatalf("focus for live crew = %+v, %t", got, ok)
	}
	if _, ok := responses.Focus("demo-worker"); ok {
		t.Fatal("Activity focus found a worker outside the crew")
	}
	if _, ok := responses.Focus(""); ok {
		t.Fatal("Activity focus found an absent member")
	}
	if got, ok := responses.WaitingFor("permission"); !ok || got.ActivityPane != permission {
		t.Fatalf("individual permission target = %+v, %t", got, ok)
	}
	members[1].Blocked, members[4].Blocked = false, false
	responses = JudgeActivity(turn, true, members, now).Responses(members, panes, true)
	if want := []HumanResponse{{ActivityPane: sender, Question: TurnQuestion}}; !slices.Equal(responses.Waiting, want) || responses.Primary != want[0] {
		t.Fatalf("turn targets = %+v, want %+v", responses, want)
	}
}

func TestActivityStallUsesTheLatestCrewTimeOnly(t *testing.T) {
	at := time.Unix(1000, 0)
	members := []ActivityObservation{
		{Label: "old", Crew: true, Stopped: true, SeenAt: at, Seen: true, Sequence: 10},
		{Label: "latest", Crew: true, Stopped: true, SeenAt: at.Add(time.Second), Seen: true, Sequence: 1},
		{Label: "worker", Stopped: true, SeenAt: at.Add(time.Minute), Seen: true},
		{Label: "absent", Crew: true, SeenAt: at.Add(time.Hour)},
	}
	now := at.Add(2 * time.Hour)
	got := JudgeActivity(nil, true, members, now).Responses(members, nil, true).Stall
	if got == nil || !got.Latest.Equal(at.Add(time.Second)) {
		t.Fatalf("stalled time = %+v", got)
	}
	members[0].Stopped, members[0].Working = false, true
	if got := JudgeActivity(nil, true, members, now).Responses(members, nil, true).Stall; got != nil {
		t.Fatalf("working team has a stall: %+v", got)
	}
}

func TestLiveActivityReadinessDefaultsToStopped(t *testing.T) {
	for _, tc := range []struct {
		readiness Readiness
		want      ActivityState
	}{
		{Unknown, ActivityStopped}, {Idle, ActivityStopped}, {Done, ActivityStopped},
		{Working, ActivityWorking}, {WaitingForPermission, ActivityBlocked}, {Readiness(255), ActivityStopped},
	} {
		if got := tc.readiness.ActivityState(); got != tc.want {
			t.Errorf("activity for %v = %v, want %v", tc.readiness, got, tc.want)
		}
	}
}

func TestActivityResponseOrderUsesTheDefinitionOrObservedSequence(t *testing.T) {
	members := []ActivityObservation{
		{Crew: true, Blocked: true, Label: "c", Pane: ActivityPane{Member: "c"}, Sequence: 3},
		{Crew: true, Blocked: true, Label: "a", Pane: ActivityPane{Member: "a"}, Sequence: 1},
		{Crew: true, Blocked: true, Label: "b", Pane: ActivityPane{Member: "b"}, Sequence: 3},
	}
	judgement := JudgeActivity(nil, false, members, time.Unix(1000, 0))
	for _, tc := range []struct {
		definition bool
		order      []string
	}{{true, []string{"c", "a", "b"}}, {false, []string{"b", "c", "a"}}} {
		responses := judgement.Responses(members, nil, tc.definition)
		var order []string
		for _, response := range responses.Waiting {
			order = append(order, response.Member)
		}
		if !slices.Equal(order, tc.order) {
			t.Errorf("response order with definition %t = %v, want %v", tc.definition, order, tc.order)
		}
	}
}
