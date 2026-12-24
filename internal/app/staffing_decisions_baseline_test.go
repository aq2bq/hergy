package app

import (
	"errors"
	"reflect"
	"testing"

	"github.com/aq2bq/hergy/internal/activity"
	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/staffing/startrequest"
)

func TestStartNameDefaultsAndNormalizesExplicitNames(t *testing.T) {
	def, err := name.ParseDefinitionName("demo")
	if err != nil {
		t.Fatal(err)
	}
	for raw, want := range map[string]string{"": "demo", " \t": "demo", " demo-alt ": "demo-alt"} {
		in := StartInput{Request: startrequest.Request{Definition: def, Name: raw}}
		if got, err := startName(in); got != want || err != nil {
			t.Errorf("startName(%q) = %q, %v, want %q", raw, got, err, want)
		}
	}
	in := StartInput{Request: startrequest.Request{Definition: def, Name: "two words"}}
	_, err = startName(in)
	if refusal, ok := errors.AsType[*Refusal](err); !ok || refusal.Kind != "invalid" || refusal.At != "name" {
		t.Fatalf("invalid name refusal = %v", err)
	}
}

func TestApplyGroupsKeepFirstTeamAndMemberOrder(t *testing.T) {
	first := PlannedMember{Team: RunningTeam{Name: name.Observe("b")}, State: "first"}
	second := PlannedMember{Team: RunningTeam{Name: name.Observe("a")}, State: "second"}
	third := PlannedMember{Team: RunningTeam{Name: name.Observe("b")}, State: "third"}
	selected := ApplySelection{Selected: []PlannedMember{first, second, third}}
	if got, want := selected.Teams(), []string{"b", "a"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("team order = %v, want %v", got, want)
	}
	if got, want := selected.Groups(), [][]PlannedMember{{first, third}, {second}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("group order = %v, want %v", got, want)
	}
}

func TestApplyBrokenDefinitionRequiresAnObservedAgent(t *testing.T) {
	running := RunningTeam{Name: name.Observe("demo"), Broken: "cannot read demo"}
	agent := name.Observe("demo-lead")
	for _, live := range []bool{false, true} {
		var judged activity.Team
		var readiness map[string]staffing.MemberReadiness
		if live {
			judged.Nodes = []activity.Node{{Agent: agent}}
			readiness = map[string]staffing.MemberReadiness{agent.String(): staffing.MemberUnobserved}
		}
		var plan DeliveryPlan
		planTeam(&plan, running, judged, byAgentOf(judged), readiness, nil)
		if shown := len(plan.Apply.Teams) != 0; shown != live {
			t.Errorf("observed agent %t: broken definition shown %t", live, shown)
		}
	}
}
