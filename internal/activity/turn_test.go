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
		want     turntaking.InstanceActivity
	}{
		{"permission before human turn", []string{"blocked", "working"}, fixtureTurn("human", "", time.Time{}), true, turntaking.WaitingAnswer},
		{"human before working", []string{"idle", "working"}, fixtureTurn("human", "lead", time.Time{}), true, turntaking.WaitingTurn},
		{"working", []string{"working"}, fixtureTurn("lead", "", time.Time{}), true, turntaking.TeamWorking},
		{"member owns stopped turn", []string{"idle"}, fixtureTurn("lead", "", time.Time{}), true, turntaking.Stalled},
		{"human owns stopped turn", []string{"idle"}, fixtureTurn("human", "lead", time.Time{}), true, turntaking.WaitingTurn},
		{"no watcher ignores old human turn", []string{"idle"}, fixtureTurn("human", "", time.Time{}), false, turntaking.Stalled},
		{"no state ignores topology", []string{"idle"}, nil, true, turntaking.Stalled},
		{"no watcher still sees work", []string{"working"}, fixtureTurn("human", "", time.Time{}), false, turntaking.TeamWorking},
		{"no state still sees permission", []string{"blocked"}, nil, true, turntaking.WaitingAnswer},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := Input{Instance: fixtureSeen("demo"), Graph: graphOf([]string{"lead", "dev"}, [2]string{"lead", "human"}), Turn: c.turn, Watching: c.watching, Now: now}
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
	got := Of(Input{Instance: fixtureSeen("demo"), Graph: graphOf([]string{"lead", "dev"}, [2]string{"dev", "human"}),
		Agents:   []Agent{{Agent: fixtureSeen("demo-lead"), Node: fixtureSeen("lead"), Status: "idle", Seq: 1}, {Agent: fixtureSeen("demo-dev"), Node: fixtureSeen("dev"), Status: "idle", Seq: 9}},
		Watching: true, Turn: fixtureTurn("human", "lead", now.Add(-time.Minute)), Now: now})
	for _, node := range got.Nodes {
		if (node.State == HandedOver) != (node.Name == "lead") {
			t.Fatalf("wrong sender marked: %+v", got.Nodes)
		}
	}
}

func TestOfDoesNotMarkAHumanHandoffWithoutAWatcher(t *testing.T) {
	got := Of(Input{Instance: fixtureSeen("demo"), Graph: graphOf([]string{"lead"}, [2]string{"lead", "human"}),
		Agents: []Agent{{Agent: fixtureSeen("demo-lead"), Node: fixtureSeen("lead"), Status: "idle"}},
		Turn:   fixtureTurn("human", "lead", time.Time{}), Watching: false, Now: now})
	if got.State != turntaking.Stalled || got.Nodes[0].State != Idle {
		t.Fatalf("old handoff was trusted: %+v", got)
	}
}

func fixtureTurn(holder, from string, since time.Time) *turntaking.DisplayReading {
	display := turntaking.DisplayReading{Holder: holder, From: from, Since: since, OutsideHeld: holder == "human"}
	return &display
}

func TestOfKeepsObservedOrderForEqualChangeSequences(t *testing.T) {
	for _, tc := range []struct {
		status string
		state  turntaking.InstanceActivity
	}{
		{"blocked", turntaking.WaitingAnswer},
		{"idle", turntaking.Stalled},
	} {
		t.Run(tc.status, func(t *testing.T) {
			first := ago(3 * time.Minute)
			in := Input{
				Instance: fixtureSeen("demo"), Now: now, Graph: graphOf([]string{"zeta", "alpha"}),
				Agents: []Agent{
					{Agent: fixtureSeen("demo-alpha"), Node: fixtureSeen("alpha"), Status: tc.status, Seq: 9},
					{Agent: fixtureSeen("demo-zeta"), Node: fixtureSeen("zeta"), Status: tc.status, Seq: 9},
					{Agent: fixtureSeen("demo-worker"), Status: tc.status, Seq: 9},
				},
				Seen: map[string]Watch{"demo-zeta": first, "demo-alpha": ago(time.Minute)},
			}
			got := Of(in)
			if got.Last != "zeta" || got.State != tc.state || !got.At.Equal(first.At) || got.Stalled != 3*time.Minute {
				t.Fatalf("activity = %+v, want the first configured member and its time", got)
			}
			if got.Nodes[0].Name != "alpha" || got.Nodes[1].Name != "zeta" {
				t.Fatalf("nodes = %+v, want name order for equal change sequences", got.Nodes)
			}
		})
	}
}

func TestOfUsesTheLastMatchingSenderWatchForAnUndatedHandoff(t *testing.T) {
	got := Of(Input{
		Instance: fixtureSeen("demo"), Now: now, Graph: graphOf([]string{"lead"}),
		Watching: true, Turn: fixtureTurn("human", "lead", time.Time{}),
		Agents: []Agent{
			{Agent: fixtureSeen("demo-lead"), Node: fixtureSeen("lead"), Status: "idle"},
			{Agent: fixtureSeen("lead"), Status: "working"},
		},
		Seen: map[string]Watch{"demo-lead": ago(time.Minute), "lead": watchedAgo(2 * time.Minute)},
	})
	if got.State != turntaking.WaitingTurn || got.Last != "lead" || got.Stalled != 2*time.Minute || !got.Lower || !got.At.IsZero() {
		t.Fatalf("activity = %+v, want the last matching sender's duration and no working timestamp", got)
	}
}

func TestSortPutsPermissionBeforeATurnAtTheSameDuration(t *testing.T) {
	teamInstances := []Instance{
		{Name: fixtureSeen("alpha"), State: turntaking.WaitingTurn, Stalled: time.Minute},
		{Name: fixtureSeen("zeta"), State: turntaking.WaitingAnswer, Stalled: time.Minute},
		{Name: fixtureSeen("beta"), State: turntaking.WaitingAnswer, Stalled: time.Minute},
	}
	Sort(teamInstances)
	want := []string{"beta", "zeta", "alpha"}
	for i, name := range want {
		if teamInstances[i].Name.String() != name {
			t.Fatalf("team order = %v, want %v", names(teamInstances), want)
		}
	}
}

func TestOfShowsTeamReplyWaitOnlyWhenNoOneNeedsPermissionOrIsWorking(t *testing.T) {
	for _, tc := range []struct {
		name, status string
		watching     bool
		want         string
	}{
		{"waiting for audit", "idle", true, "waiting-for-team"},
		{"working despite the handoff", "working", true, "working"},
		{"permission before the handoff", "blocked", true, "waiting-for-permission"},
		{"checkpoint of an unwatched team", "idle", false, "stalled"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := Of(Input{Instance: fixtureSeen("studio"), Now: now, Watching: tc.watching,
				Graph: graphOf([]string{"lead"}), Turn: fixtureTurn("@audit/writer", "lead", now.Add(-4*time.Minute)),
				Agents: []Agent{{Agent: fixtureSeen("studio-lead"), Node: fixtureSeen("lead"), Status: tc.status}}})
			if state := string(InstanceTerm(got.State)); state != tc.want {
				t.Fatalf("state = %q, want %q", state, tc.want)
			}
			if tc.want == "waiting-for-team" && (got.Line != "waiting for another team (@audit/writer) for 4 minutes" ||
				got.Stalled != 4*time.Minute || len(got.Responses.Waiting) != 0 || got.Responses.Stall != nil) {
				t.Fatalf("team wait = %+v", got)
			}
		})
	}
}

func TestSortPlacesTeamReplyWaitAmongWorkingTeams(t *testing.T) {
	waiting := turntaking.JudgeActivity(fixtureTurn("@audit", "lead", now.Add(-time.Hour)), true, nil, now).State()
	instances := []Instance{
		{Name: fixtureSeen("z-waiting"), State: waiting, Stalled: time.Hour},
		{Name: fixtureSeen("stalled"), State: turntaking.Stalled},
		{Name: fixtureSeen("a-working"), State: turntaking.TeamWorking},
		{Name: fixtureSeen("answer"), State: turntaking.WaitingAnswer},
	}
	Sort(instances)
	for i, want := range []string{"answer", "stalled", "a-working", "z-waiting"} {
		if instances[i].Name.String() != want {
			t.Fatalf("order = %v, want %q at %d", names(instances), want, i)
		}
	}
	if instances[3].BoardRank != instances[2].BoardRank {
		t.Fatalf("waiting rank = %d, working rank = %d", instances[3].BoardRank, instances[2].BoardRank)
	}
}
