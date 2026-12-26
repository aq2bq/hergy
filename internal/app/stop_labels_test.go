package app

import (
	"slices"
	"testing"

	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"

	"github.com/aq2bq/hergy/internal/staffing"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
)

func TestStopMemberLabelsFollowTheTemplateOrder(t *testing.T) {
	run := staffingrex.Running{Instance: fixtureRunningTeam("demo")}
	tabs := []staffingrex.InstanceTab{{
		Label: run.Instance.Observation(),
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
	observed := staffingrex.ObserveInstanceDown(tabs, run.Instance.Observation())
	if got := observed.MemberLabels(run.Instance.Observation(), built.Starts); !slices.Equal(got, want) {
		t.Fatalf("stop labels = %v; want %v", got, want)
	}
}
