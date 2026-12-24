package ops

import (
	"slices"
	"testing"

	"github.com/aq2bq/hergy/internal/staffing"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/ops/internal/team"
)

func TestStopMemberLabelsFollowTheDefinitionOrder(t *testing.T) {
	run := team.Running{Team: fixtureRunningTeam("demo")}
	tabs := []team.Tab{{
		Label: run.Team.Observation(),
		Panes: []domainname.Seen{
			fixtureSeen("demo-retired"), fixtureSeen("demo-builder"),
			fixtureSeen("demo-turns"), fixtureSeen("demo-lead"),
		},
	}}
	built := &Resolved{}
	for _, short := range []string{"lead", "builder", "reviewer"} {
		member, _ := domainname.ParseMemberName(short)
		built.Starts = append(built.Starts, staffing.MemberStart{Short: member.Short()})
	}
	want := []string{"lead", "builder", "retired"}
	if got := stopMemberLabels(run, tabs, built); !slices.Equal(got, want) {
		t.Fatalf("stop labels = %v; want %v", got, want)
	}
}
