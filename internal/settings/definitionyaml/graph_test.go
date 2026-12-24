package definitionyaml

import (
	"reflect"
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/settings"
)

// turn is one edge a settings file writes in turns:, so a test does not spell
// out the kinds.
func turn(from, to settings.NodeID) settings.Edge { return settings.Edge{From: from, To: to} }

func memberID(name string) settings.NodeID {
	return settings.NodeID{Kind: settings.KindMember, Name: name}
}

func humanID() settings.NodeID { return settings.Human{}.ID() }

// TestNewGraphMakesTheWorkerEdges: a settings file writes the turns and the
// workers; the turn from the worker back to the member that hired it is made
// here, because it is always there (I12c).
func TestNewGraphMakesTheWorkerEdges(t *testing.T) {
	turns := []settings.Edge{turn(memberID("lead"), humanID())}
	g := settings.NewGraph(
		[]settings.MemberNode{{Name: fixtureMemberName("lead"), Role: "lead", Profile: "claude-main"}, {Name: fixtureMemberName("impl"), Role: "impl", Profile: "claude-main"}},
		[]settings.WorkerSlot{{From: "lead", Purpose: testPurpose("調査"), Profile: "seeker"}},
		turns,
	)
	want := []settings.Edge{
		turn(memberID("lead"), humanID()),
		turn(memberID("lead"), workerID("lead", "調査")),
		turn(workerID("lead", "調査"), memberID("lead")),
	}
	if !reflect.DeepEqual(g.Edges, want) {
		t.Errorf("edges = %v, want %v", g.Edges, want)
	}
	if !reflect.DeepEqual(g.DefinedEdges, turns) {
		t.Errorf("turns = %v, want %v", g.DefinedEdges, turns)
	}
	if out := g.Out(memberID("lead")); len(out) != 2 || out[1].To != workerID("lead", "調査") {
		t.Errorf("Out(lead) = %v", out)
	}
	if out := g.Out(workerID("lead", "調査")); len(out) != 1 || out[0].To != memberID("lead") {
		t.Errorf("Out(worker) = %v", out)
	}
	if !g.ReachesHuman() {
		t.Error("ReachesHuman = false: the turn to the human was written")
	}
}

func TestGraphFindsItsNodes(t *testing.T) {
	g := settings.NewGraph([]settings.MemberNode{{Name: fixtureMemberName("lead"), Role: "lead"}}, nil, nil)
	if member, ok := g.Member("lead"); !ok || member.Role != "lead" {
		t.Errorf("Member(lead) = %+v, %v", member, ok)
	}
	if _, ok := g.Member("nobody"); ok {
		t.Error("Member(nobody) found a member")
	}
	if _, ok := g.Node(g.Human.ID()); !ok {
		t.Error("the human is not a node of the graph")
	}
	if _, ok := g.Node(workerID("lead", "調査")); ok {
		t.Error("a worker that is not in the graph was found")
	}
}

func TestGraphCheck(t *testing.T) {
	t.Run("a sound graph has no problem", func(t *testing.T) {
		g := settings.NewGraph(
			[]settings.MemberNode{{Name: fixtureMemberName("lead")}, {Name: fixtureMemberName("impl")}},
			[]settings.WorkerSlot{{From: "lead", Purpose: testPurpose("調査"), Profile: "seeker"}},
			[]settings.Edge{turn(humanID(), memberID("lead")), turn(memberID("lead"), memberID("impl")), turn(memberID("impl"), humanID())},
		)
		if problems := g.Check(); len(problems) != 0 {
			t.Errorf("Check = %+v, want nothing", problems)
		}
	})
	t.Run("a worker whose member is not there", func(t *testing.T) {
		g := settings.NewGraph(nil, []settings.WorkerSlot{{From: "lead", Purpose: testPurpose("調査")}}, []settings.Edge{turn(humanID(), humanID())})
		problems := g.Check()
		var found *settings.Problem
		for i := range problems {
			if problems[i].Key == "error.graph_worker_from" {
				found = &problems[i]
			}
		}
		if found == nil {
			t.Fatalf("Check = %+v, want the worker's from", problems)
		}
		if got := found.Args; len(got) != 1 || got[0] != "lead" {
			t.Errorf("the problem names %v, want lead", got)
		}
	})
	t.Run("a turn whose ends are not nodes", func(t *testing.T) {
		g := settings.NewGraph([]settings.MemberNode{{Name: fixtureMemberName("lead")}}, nil, []settings.Edge{
			turn(humanID(), memberID("lead")), turn(memberID("lead"), memberID("impl")), turn(memberID("lead"), humanID()),
		})
		problems := g.Check()
		if len(problems) != 1 || problems[0].Key != "error.graph_edge_to" {
			t.Fatalf("Check = %+v, want the edge's end", problems)
		}
		if got := problems[0].Args; len(got) != 2 || got[1] != "impl" {
			t.Errorf("the problem names %v, want the end impl", got)
		}
	})
	t.Run("the same turn twice", func(t *testing.T) {
		g := settings.NewGraph([]settings.MemberNode{{Name: fixtureMemberName("lead")}}, nil, []settings.Edge{
			turn(humanID(), memberID("lead")), turn(memberID("lead"), humanID()), turn(memberID("lead"), humanID()),
		})
		problems := g.Check()
		if len(problems) != 1 || problems[0].Key != "error.graph_edge_twice" {
			t.Fatalf("Check = %+v, want the repeated turn", problems)
		}
	})
	t.Run("a turn to itself", func(t *testing.T) {
		g := settings.NewGraph([]settings.MemberNode{{Name: fixtureMemberName("lead")}}, nil, []settings.Edge{turn(humanID(), memberID("lead")), turn(memberID("lead"), humanID()), turn(memberID("lead"), memberID("lead"))})
		problems := g.Check()
		if len(problems) != 1 || problems[0].Key != "error.graph_self_loop" {
			t.Fatalf("Check = %+v, want the turn to itself", problems)
		}
	})
	// I12a: every node hands the turn on.
	t.Run("a member who hands the turn to nobody", func(t *testing.T) {
		g := settings.NewGraph([]settings.MemberNode{{Name: fixtureMemberName("lead")}, {Name: fixtureMemberName("impl")}}, nil, []settings.Edge{turn(humanID(), memberID("lead")), turn(memberID("lead"), humanID())})
		problems := g.Check()
		if len(problems) != 1 || problems[0].Key != "error.graph_member_no_turn" {
			t.Fatalf("Check = %+v, want the member with no turn", problems)
		}
		if got := problems[0].Args; len(got) != 4 || got[0] != "impl" || got[1] != "impl" || got[2] != "impl" || got[3] != "lead" {
			t.Errorf("the problem names %v, want impl with lead as its example", got)
		}
	})
	t.Run("a human who hands the turn to nobody", func(t *testing.T) {
		g := settings.NewGraph([]settings.MemberNode{{Name: fixtureMemberName("lead")}}, nil, []settings.Edge{turn(memberID("lead"), humanID())})
		problems := g.Check()
		if len(problems) != 1 || problems[0].Key != "error.graph_human_no_turn" {
			t.Fatalf("Check = %+v, want the human with no turn", problems)
		}
		if got := problems[0].Args; len(got) != 1 || got[0] != "lead" {
			t.Errorf("the human's sentence names %v, want lead as its example", got)
		}
	})
	// I12b: at least one turn reaches the human. A worker's turn back to its
	// member is not a turn to the human.
	t.Run("no turn reaches the human", func(t *testing.T) {
		g := settings.NewGraph(
			[]settings.MemberNode{{Name: fixtureMemberName("lead")}, {Name: fixtureMemberName("impl")}},
			[]settings.WorkerSlot{{From: "lead", Purpose: testPurpose("調査"), Profile: "seeker"}},
			[]settings.Edge{turn(humanID(), memberID("lead")), turn(memberID("lead"), memberID("impl")), turn(memberID("impl"), memberID("lead"))},
		)
		problems := g.Check()
		if len(problems) != 1 || problems[0].Key != "error.graph_no_turn_reaches_human" {
			t.Fatalf("Check = %+v, want the turn that never reaches the human", problems)
		}
		if got := problems[0].Args; len(got) != 1 || got[0] != "lead" {
			t.Errorf("the problem names %v, want lead as its example", got)
		}
	})
}

// TestNodeIDsAreWrittenTheWaySettingsWriteThem: the human by "human", a member by
// its name, another kind as "<kind>:<name>" (d-11f8).
func TestNodeIDsAreWrittenTheWaySettingsWriteThem(t *testing.T) {
	cases := []struct {
		id   settings.NodeID
		want string
	}{
		{settings.Human{}.ID(), "human"},
		{memberID("lead"), "lead"},
		{workerID("lead", "調査"), "worker:lead/調査"},
		{workerID("impl", "試作"), "worker:impl/試作"},
		{settings.NodeID{Kind: settings.NodeKind("team"), Name: "review"}, "team:review"},
	}
	for _, tc := range cases {
		if got := tc.id.String(); got != tc.want {
			t.Errorf("NodeID%+v.String() = %q, want %q", tc.id, got, tc.want)
		}
	}
	if got := (settings.Edge{From: memberID("lead"), To: settings.Human{}.ID()}).String(); got != "lead -> human" {
		t.Errorf("Edge.String() = %q, want lead -> human", got)
	}
}

// workerID is a worker node's identity, so a test does not spell out the kind.
func workerID(from, purpose string) settings.NodeID {
	return settings.WorkerSlot{From: from, Purpose: testPurpose(purpose)}.ID()
}

// TestGraphCheckRefusesACutOffTurn: I13a (every member is reached from the
// human) and I13b (the turn comes back from every member to the human), the
// three shapes ac-7c06 names (r-bc26). A member with no turn at all is I12a's
// alone, so the sentence is not said twice.
func TestGraphCheckRefusesACutOffTurn(t *testing.T) {
	keys := func(problems []settings.Problem) []string {
		var out []string
		for _, p := range problems {
			out = append(out, p.Field+" "+p.Key)
		}
		return out
	}
	t.Run("an island: two members the turn never reaches and never comes back from", func(t *testing.T) {
		g := settings.NewGraph([]settings.MemberNode{{Name: fixtureMemberName("a")}, {Name: fixtureMemberName("b")}, {Name: fixtureMemberName("c")}}, nil, []settings.Edge{
			turn(humanID(), memberID("a")), turn(memberID("a"), humanID()),
			turn(memberID("b"), memberID("c")), turn(memberID("c"), memberID("b")),
		})
		want := []string{
			"node:b error.graph_member_unreached", "node:b error.graph_member_no_way_back",
			"node:c error.graph_member_unreached", "node:c error.graph_member_no_way_back",
		}
		if got := keys(g.Check()); strings.Join(got, ",") != strings.Join(want, ",") {
			t.Fatalf("Check = %v, want %v", got, want)
		}
		problems := g.Check()
		if got := problems[0].Args; len(got) != 4 || got[0] != "b" || got[2] != "a" || got[3] != "b" {
			t.Errorf("the unreached sentence names %v, want b reached from a", got)
		}
		if got := problems[1].Args; len(got) != 4 || got[0] != "b" || got[2] != "b" || got[3] != "a" {
			t.Errorf("the no-way-back sentence names %v, want b returning through a", got)
		}
	})
	t.Run("no way back: a ring the turn enters and never leaves", func(t *testing.T) {
		g := settings.NewGraph([]settings.MemberNode{{Name: fixtureMemberName("a")}, {Name: fixtureMemberName("b")}, {Name: fixtureMemberName("c")}}, nil, []settings.Edge{
			turn(humanID(), memberID("a")), turn(memberID("a"), memberID("b")), turn(memberID("b"), memberID("c")),
			turn(memberID("c"), memberID("b")), turn(memberID("a"), humanID()),
		})
		want := []string{"node:b error.graph_member_no_way_back", "node:c error.graph_member_no_way_back"}
		if got := keys(g.Check()); strings.Join(got, ",") != strings.Join(want, ",") {
			t.Fatalf("Check = %v, want %v", got, want)
		}
	})
	t.Run("unreached: a member nobody hands the turn to", func(t *testing.T) {
		g := settings.NewGraph([]settings.MemberNode{{Name: fixtureMemberName("a")}, {Name: fixtureMemberName("b")}}, nil, []settings.Edge{
			turn(humanID(), memberID("a")), turn(memberID("a"), humanID()), turn(memberID("b"), memberID("a")),
		})
		want := []string{"node:b error.graph_member_unreached"}
		if got := keys(g.Check()); strings.Join(got, ",") != strings.Join(want, ",") {
			t.Fatalf("Check = %v, want %v", got, want)
		}
	})
	t.Run("a member with no turn is I12a's alone", func(t *testing.T) {
		g := settings.NewGraph([]settings.MemberNode{{Name: fixtureMemberName("a")}, {Name: fixtureMemberName("b")}}, nil, []settings.Edge{turn(humanID(), memberID("a")), turn(memberID("a"), humanID())})
		want := []string{"node:b error.graph_member_no_turn"}
		if got := keys(g.Check()); strings.Join(got, ",") != strings.Join(want, ",") {
			t.Fatalf("Check = %v, want %v", got, want)
		}
	})
	t.Run("the 2026-11-05 team: dev reached through spec and back through spec and lead", func(t *testing.T) {
		g := settings.NewGraph([]settings.MemberNode{{Name: fixtureMemberName("lead")}, {Name: fixtureMemberName("spec")}, {Name: fixtureMemberName("dev")}},
			[]settings.WorkerSlot{{From: "spec", Purpose: testPurpose("開発"), Profile: "ds4f"}},
			[]settings.Edge{
				turn(humanID(), memberID("lead")), turn(memberID("lead"), humanID()), turn(memberID("lead"), memberID("spec")),
				turn(memberID("spec"), memberID("lead")), turn(memberID("dev"), memberID("spec")), turn(memberID("spec"), memberID("dev")),
			})
		if problems := g.Check(); len(problems) != 0 {
			t.Errorf("Check = %+v, want nothing: the ring is whole, the stall was the handing, not the shape", problems)
		}
	})
}
