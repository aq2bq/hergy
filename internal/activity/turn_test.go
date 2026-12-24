package activity

import (
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/turntaking"
)

func TestOfUsesTheTurnOnlyWithAWatcher(t *testing.T) {
	cases := []struct {
		name     string
		statuses []string
		turn     *turntaking.DisplayReading
		watching bool
		want     State
	}{
		{"permission before human turn", []string{"blocked", "working"}, fixtureTurn("human", "", time.Time{}), true, WaitingAnswer},
		{"human before working", []string{"idle", "working"}, fixtureTurn("human", "lead", time.Time{}), true, WaitingTurn},
		{"working", []string{"working"}, fixtureTurn("lead", "", time.Time{}), true, Working},
		{"member owns stopped turn", []string{"idle"}, fixtureTurn("lead", "", time.Time{}), true, Stalled},
		{"human owns stopped turn", []string{"idle"}, fixtureTurn("human", "lead", time.Time{}), true, WaitingTurn},
		{"no watcher ignores old human turn", []string{"idle"}, fixtureTurn("human", "", time.Time{}), false, Stalled},
		{"no state ignores topology", []string{"idle"}, nil, true, Stalled},
		{"no watcher still sees work", []string{"working"}, fixtureTurn("human", "", time.Time{}), false, Working},
		{"no state still sees permission", []string{"blocked"}, nil, true, WaitingAnswer},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := Input{Team: fixtureSeen("demo"), Graph: graphOf([]string{"lead", "dev"}, [2]string{"lead", "human"}), Turn: c.turn, Watching: c.watching, Now: now}
			for i, status := range c.statuses {
				name := []string{"lead", "dev"}[i]
				in.Agents = append(in.Agents, Agent{Agent: fixtureSeen("demo-" + name), Node: fixtureSeen(name), Status: status, Seq: i + 1})
			}
			if got := Of(in); got.State != c.want {
				t.Fatalf("state = %v, want %v", got.State, c.want)
			}
		})
	}
}

func TestOfMarksTheTurnSenderInsteadOfTheLastStop(t *testing.T) {
	got := Of(Input{Team: fixtureSeen("demo"), Graph: graphOf([]string{"lead", "dev"}, [2]string{"dev", "human"}),
		Agents:   []Agent{{Agent: fixtureSeen("demo-lead"), Node: fixtureSeen("lead"), Status: "idle", Seq: 1}, {Agent: fixtureSeen("demo-dev"), Node: fixtureSeen("dev"), Status: "idle", Seq: 9}},
		Watching: true, Turn: fixtureTurn("human", "lead", now.Add(-time.Minute)), Now: now})
	for _, node := range got.Nodes {
		if (node.State == HandedOver) != (node.Name == "lead") {
			t.Fatalf("wrong sender marked: %+v", got.Nodes)
		}
	}
}

func TestOfDoesNotMarkAHumanHandoffWithoutAWatcher(t *testing.T) {
	got := Of(Input{Team: fixtureSeen("demo"), Graph: graphOf([]string{"lead"}, [2]string{"lead", "human"}),
		Agents: []Agent{{Agent: fixtureSeen("demo-lead"), Node: fixtureSeen("lead"), Status: "idle"}},
		Turn:   fixtureTurn("human", "lead", time.Time{}), Watching: false, Now: now})
	if got.State != Stalled || got.Nodes[0].State != Idle {
		t.Fatalf("old handoff was trusted: %+v", got)
	}
}

func fixtureTurn(holder, from string, since time.Time) *turntaking.DisplayReading {
	display := turntaking.DisplayReading{Holder: holder, From: from, Since: since, OutsideHeld: holder == "human"}
	return &display
}
