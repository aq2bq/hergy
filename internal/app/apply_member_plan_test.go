package app

import (
	"testing"

	"github.com/aq2bq/hergy/internal/activity"
	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/settings"
	"github.com/aq2bq/hergy/internal/settings/definitionfile"
	"github.com/aq2bq/hergy/internal/staffing"
)

func TestApplyPlanKeepsMissingRemovedAndReplacementMembers(t *testing.T) {
	if err := i18n.Init(); err != nil {
		t.Fatal(err)
	}
	team, err := name.ParseTeamName("demo")
	if err != nil {
		t.Fatal(err)
	}
	starts := []staffing.MemberStart{}
	for _, label := range []string{"absent", "changed"} {
		member, err := name.ParseMemberName(label)
		if err != nil {
			t.Fatal(err)
		}
		agent, err := team.Member(member)
		if err != nil {
			t.Fatal(err)
		}
		starts = append(starts, staffing.MemberStart{Name: agent})
	}
	changed := activity.Node{Agent: name.Observe("demo-changed"), State: activity.Idle}
	removed := activity.Node{Agent: name.Observe("demo-removed"), State: activity.Idle}
	worker := activity.Node{Agent: name.Observe("demo-worker"), State: activity.Idle}
	judged := activity.Team{Nodes: []activity.Node{changed}, Hired: []activity.Node{removed, worker}}
	definition := &definitionfile.File{}
	definition.Graph = settings.NewGraph(nil, nil, nil)
	running := RunningTeam{Name: name.Observe("demo"), Built: &Resolved{Starts: starts, Team: ResolvedTeam{Definition: definition}}}
	plan := DeliveryPlan{Members: map[string]PlannedMember{}}
	planTeam(&plan, running, judged, byAgentOf(judged), map[string]staffing.MemberReadiness{
		"demo-changed": staffing.MemberStopped,
	}, func(RunningTeam) deliveryDrift {
		return deliveryDrift{
			receipts: map[string]staffing.Receipt{"demo-removed": {}},
			members:  map[string]memberDrift{"demo-changed": {Start: true}},
		}
	})
	if len(plan.Members) != 3 || plan.Apply.Count != 3 || len(plan.Apply.Teams) != 1 {
		t.Fatalf("apply team = %+v", plan)
	}
	for i, want := range []struct {
		name string
		how  staffing.Action
		lost bool
	}{
		{"demo-absent", staffing.Start, false},
		{"demo-changed", staffing.Refresh, true},
		{"demo-removed", staffing.Cannot, false},
	} {
		member := plan.Apply.Teams[0].Members[i]
		if member.Name != want.name || member.How != want.how || member.ConversationLost != want.lost || member.CanApply != want.how.CanApply() {
			t.Errorf("apply member = %+v, want %+v", member, want)
		}
	}
	if got := plan.Members["demo-removed"].Rule; got != "apply.removed" {
		t.Errorf("removed member rule = %q", got)
	}
}
