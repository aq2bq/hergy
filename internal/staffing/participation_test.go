package staffing

import (
	"slices"
	"testing"
	"time"
)

func TestLaunchParticipationsFollowRegisteredStartsAndHires(t *testing.T) {
	const launchRef LaunchRef = "launch"
	hiredAt := time.Unix(123, 0).UTC()
	launch := Restore(Registration{
		Ref:      launchRef,
		Instance: "demo",
		Hires: []Hire{
			{Name: "demo-helper", From: "zeta", Time: hiredAt},
			{Name: "demo-never-started", From: "zeta", Time: hiredAt},
		},
		Watcher: WatcherPlacement{Ref: "watcher", Label: "demo-turns", Pane: "watcher-pane"},
		Invocations: map[string]Invocation{
			"demo-zeta":   {Label: "demo-zeta", ID: "registered", Pane: "registered-pane"},
			"demo-helper": {Label: "demo-helper", ID: "worker", Pane: "worker-pane"},
			"demo-beta":   {Label: "demo-beta", ID: "requested"},
		},
	})
	beta := MemberRef{Launch: launchRef, Name: "demo-beta"}
	helper := MemberRef{Launch: launchRef, Name: "demo-helper", Hire: HireRef{Name: "demo-helper", At: hiredAt}}
	zeta := MemberRef{Launch: launchRef, Name: "demo-zeta"}
	want := []Participation{
		{Label: "beta", Member: beta},
		{Label: "helper", Member: helper, Agent: AgentRef{Member: helper, ID: "worker", Pane: "worker-pane"}, Hirer: zeta},
		{Label: "zeta", Member: zeta, Agent: AgentRef{Member: zeta, ID: "registered", Pane: "registered-pane"}},
	}
	if got := launch.Participations(); !slices.Equal(got, want) {
		t.Fatalf("participations = %+v\nwant %+v", got, want)
	}
}
