package staffing

import (
	"slices"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/settings"
)

func TestTurnEdgesUseOnlyRegisteredMembersAndTheLastConfirmedDestinations(t *testing.T) {
	edge := func(from, to string) settings.Edge {
		return settings.Edge{From: settings.NodeID{Kind: settings.KindMember, Name: from},
			To: settings.NodeID{Kind: settings.KindMember, Name: to}}
	}
	fallback := []settings.Edge{edge("lead", "builder"), edge("lead", "draft"), edge("lead", "helper"), edge("helper", "builder")}
	for _, tc := range []struct {
		name     string
		receipts []Receipt
		want     []string
	}{
		{name: "no receipt", want: []string{"demo-builder"}},
		{name: "legacy receipt", receipts: []Receipt{{Name: "demo-lead"}}, want: []string{"demo-builder"}},
		{name: "confirmed no edges", receipts: []Receipt{{Name: "demo-lead", TurnDestinations: []string{}}}},
		{name: "confirmed in order", receipts: []Receipt{
			{Name: "demo-lead", TurnDestinations: []string{"reviewer", "human", "draft", "helper", "builder"}},
			{Name: "demo-helper", TurnDestinations: []string{"reviewer"}},
			{Name: "demo-draft", TurnDestinations: []string{"reviewer"}},
		}, want: []string{"demo-reviewer", "demo-builder"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			launch := Restore(Registration{Ref: "launch", Team: "demo", Received: tc.receipts,
				Hires: []Hire{{Name: "demo-helper", Time: time.Unix(1, 0)}},
				Invocations: map[string]Invocation{
					"demo-lead": {ID: "lead", Pane: "lead-pane"}, "demo-builder": {ID: "builder"},
					"demo-reviewer": {ID: "reviewer"}, "demo-helper": {ID: "helper", Pane: "helper-pane"},
				},
			})
			var want []TurnEdge
			for _, dest := range tc.want {
				want = append(want, TurnEdge{From: launch.Member("demo-lead"), To: launch.Member(dest)})
			}
			if got := launch.TurnEdges(fallback); !slices.Equal(got, want) {
				t.Fatalf("turn edges = %+v, want %+v", got, want)
			}
		})
	}
}
