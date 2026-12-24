package staffing

import (
	"slices"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/domain/name"
)

func TestLaunchParticipationsCombinesDefinitionHiresAndObservedPanes(t *testing.T) {
	const launchRef LaunchRef = "launch"
	hiredAt := time.Unix(123, 0).UTC()
	launch := Restore(Registration{
		Ref:  launchRef,
		Team: "demo",
		Hires: []Hire{
			{Name: "demo-helper", From: "zeta", Time: hiredAt},
		},
		Invocations: map[string]Invocation{
			"demo-zeta": {Label: "demo-zeta", ID: "registered", Pane: "registered-pane"},
		},
	})

	var configured []name.MemberName
	for _, label := range []string{"zeta", "charlie"} {
		member, err := name.ParseMemberName(label)
		if err != nil {
			t.Fatal(err)
		}
		configured = append(configured, member)
	}
	observed := []PaneObservation{
		{Label: "demo-zeta", Pane: "different-observed-pane"},
		{Label: "demo-beta", Pane: "observed-pane"},
	}

	beta := MemberRef{Launch: launchRef, Name: "demo-beta"}
	charlie := MemberRef{Launch: launchRef, Name: "demo-charlie"}
	helper := MemberRef{Launch: launchRef, Name: "demo-helper", Hire: HireRef{Name: "demo-helper", At: hiredAt}}
	zeta := MemberRef{Launch: launchRef, Name: "demo-zeta"}
	want := []Participation{
		{Label: "beta", Member: beta, Agent: AgentRef{Member: beta, Pane: "observed-pane"}},
		{Label: "charlie", Member: charlie, Agent: AgentRef{Member: charlie}},
		{Label: "helper", Member: helper, Agent: AgentRef{Member: helper}, Hirer: zeta},
		{Label: "zeta", Member: zeta, Agent: AgentRef{Member: zeta, ID: "registered", Pane: "registered-pane"}},
	}
	if got := launch.Participations(configured, observed); !slices.Equal(got, want) {
		t.Fatalf("participations = %+v\nwant %+v", got, want)
	}
}
