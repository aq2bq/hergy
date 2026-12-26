package app

import (
	"testing"

	target "github.com/aq2bq/hergy/internal/selection"

	"github.com/aq2bq/hergy/internal/activity"
	domainname "github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/options"
	"github.com/aq2bq/hergy/internal/staffing"
	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"
	"github.com/aq2bq/hergy/internal/turntaking"
)

func downInput(raw string) target.Input {
	o, e := options.Read([]string{"down", raw}).Command()
	if e != nil {
		panic(e)
	}
	return o.(*options.Down).Target
}
func TestDownChoiceKeepsLegacyWorkersAndRefusesAmbiguity(t *testing.T) {
	team := fixtureSeen("Upper")
	worker := staffing.DownWorkerName{Instance: team, Short: fixtureSeen("1"), Agent: fixtureSeen("Upper-1"), Label: fixtureSeen("worker:Upper/1")}
	teams := []domainname.Seen{team}
	resolve := func(raw string, worker staffing.DownWorkerName) (staffing.DownSelection, error) {
		input := downInput(raw)
		choice := staffing.DownRequest(input.String()).Select(teams, []staffing.DownWorkerName{worker})
		return choice, staffingrex.DownSelectionError(input.String(), teams, choice)
	}
	choice, err := resolve("Upper-1", worker)
	if err != nil || len(choice.Workers) != 1 || choice.Workers[0] != worker {
		t.Fatalf("lost observed worker: %#v, %v", choice, err)
	}
	choice, err = resolve("Upper", worker)
	if err != nil || choice.Instance != team {
		t.Fatalf("lost observed team: %#v, %v", choice, err)
	}
	worker.Short = team
	if _, err := resolve("Upper", worker); err == nil {
		t.Fatal("accepted a team/worker collision")
	}
}

func TestUnreadableTemplateKeepsObservedRowsOutsideMemberPattern(t *testing.T) {
	got := activity.Of(activity.Input{Instance: fixtureSeen("Upper"), Graph: nil, Now: activityNow, Agents: []activity.Agent{
		{Agent: fixtureSeen("Upper-1"), Node: fixtureSeen("1"), Status: "working", Seq: 1},
		{Agent: fixtureSeen("Upper-Other"), Node: fixtureSeen("Other"), Status: "idle", Seq: 2},
	}})
	if got.State != turntaking.TeamWorking || len(got.Nodes) != 2 || len(got.Hired) != 0 {
		t.Fatalf("observed rows changed: %+v", got)
	}
	byName := map[string]activity.Node{}
	for _, node := range got.Nodes {
		byName[node.Name] = node
	}
	if byName["1"].Agent.String() != "Upper-1" || byName["Other"].Agent.String() != "Upper-Other" {
		t.Fatalf("lost observed names: %+v", got.Nodes)
	}
}
