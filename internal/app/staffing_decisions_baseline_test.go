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
	def, err := name.ParseTemplateName("demo")
	if err != nil {
		t.Fatal(err)
	}
	for raw, want := range map[string]string{"": "demo", " \t": "demo", " demo-alt ": "demo-alt"} {
		in := StartInput{Request: startrequest.Request{Template: def, Name: raw}}
		if got, err := startName(in); got != want || err != nil {
			t.Errorf("startName(%q) = %q, %v, want %q", raw, got, err, want)
		}
	}
	in := StartInput{Request: startrequest.Request{Template: def, Name: "two words"}}
	_, err = startName(in)
	if refusal, ok := errors.AsType[*Refusal](err); !ok || refusal.Kind != "invalid" || refusal.At != "name" {
		t.Fatalf("invalid name refusal = %v", err)
	}
}

func TestApplyGroupsKeepFirstTeamAndMemberOrder(t *testing.T) {
	first := PlannedMember{Instance: RunningInstance{Name: name.Observe("b")}, State: "first"}
	second := PlannedMember{Instance: RunningInstance{Name: name.Observe("a")}, State: "second"}
	third := PlannedMember{Instance: RunningInstance{Name: name.Observe("b")}, State: "third"}
	selected := ApplySelection{Selected: []PlannedMember{first, second, third}}
	if got, want := selected.Instances(), []string{"b", "a"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("team order = %v, want %v", got, want)
	}
	if got, want := selected.Groups(), [][]PlannedMember{{first, third}, {second}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("group order = %v, want %v", got, want)
	}
}

func TestApplyBrokenTemplateRequiresAnObservedAgent(t *testing.T) {
	running := RunningInstance{Name: name.Observe("demo"), Broken: "cannot read demo"}
	agent := name.Observe("demo-lead")
	for _, live := range []bool{false, true} {
		var judged activity.Instance
		var readiness map[string]staffing.MemberReadiness
		if live {
			judged.Nodes = []activity.Node{{Agent: agent}}
			readiness = map[string]staffing.MemberReadiness{agent.String(): staffing.MemberUnobserved}
		}
		var plan DeliveryPlan
		planInstance(&plan, running, judged, byAgentOf(judged), readiness, nil, nil)
		if shown := len(plan.Apply.Instances) != 0; shown != live {
			t.Errorf("observed agent %t: broken template shown %t", live, shown)
		}
	}
}
