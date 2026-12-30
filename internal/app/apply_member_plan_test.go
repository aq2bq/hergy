package app

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/aq2bq/hergy/internal/activity"
	"github.com/aq2bq/hergy/internal/app/teststate"
	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/settings"
	"github.com/aq2bq/hergy/internal/settings/templatefile"
	"github.com/aq2bq/hergy/internal/staffing"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
)

func TestApplyPlanKeepsMissingRemovedAndReplacementMembers(t *testing.T) {
	if err := i18n.Init(); err != nil {
		t.Fatal(err)
	}
	team, err := name.ParseInstanceName("demo")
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
	judged := activity.Instance{Nodes: []activity.Node{changed}, Hired: []activity.Node{removed, worker}}
	template := &templatefile.File{}
	template.Graph = settings.NewGraph(nil, nil, nil)
	running := RunningInstance{Name: name.Observe("demo"), Built: &Resolved{Starts: starts, Instance: ResolvedInstance{Template: template}}}
	project := t.TempDir()
	store := staffingfile.At(project)
	record := staffingfile.LegacyRegistration{
		Backend: "rex", Instance: "demo", Template: "demo", Project: project,
		TeamYAML:  filepath.Join(project, "team.yaml"),
		Workspace: staffingfile.Workspace{ID: teststate.LaunchSession},
		Members: []staffingfile.Receipt{
			{Name: "demo-changed", Start: "old-start"},
			{Name: "demo-removed"},
		},
	}
	raw, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, store.Path(team), string(raw))
	running.state, _, err = store.Read(team)
	if err != nil {
		t.Fatal(err)
	}
	plan := DeliveryPlan{Members: map[string]PlannedMember{}}
	planInstance(&plan, running, judged, byAgentOf(judged), map[string]staffing.MemberReadiness{
		"demo-changed": staffing.MemberStopped,
		"demo-removed": staffing.MemberStopped,
		"demo-worker":  staffing.MemberStopped,
	}, func(r RunningInstance) map[string]staffing.ApplyComparison {
		return compareDelivery(r, nil)
	}, nil)
	if len(plan.Members) != 3 || plan.Apply.Count != 3 || len(plan.Apply.Instances) != 1 {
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
		member := plan.Apply.Instances[0].Members[i]
		if member.Name != want.name || member.How != want.how || member.ConversationLost != want.lost || member.CanApply != want.how.CanApply() {
			t.Errorf("apply member = %+v, want %+v", member, want)
		}
	}
	if got := plan.Members["demo-removed"].Rule; got != "apply.removed" {
		t.Errorf("removed member rule = %q", got)
	}
}
