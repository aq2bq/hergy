package settings

import (
	"reflect"
	"slices"
	"testing"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
)

func settingMember(t *testing.T, name string) MemberNode {
	t.Helper()
	parsed, err := domainname.ParseMemberName(name)
	if err != nil {
		t.Fatal(err)
	}
	return MemberNode{Name: parsed}
}

func settingWorker(t *testing.T, from, purpose string) WorkerSlot {
	t.Helper()
	parsed, err := domainname.ParsePurpose(purpose)
	if err != nil {
		t.Fatal(err)
	}
	return WorkerSlot{From: from, Purpose: parsed, Profile: "coder"}
}

func TestGraphKeepsDefinedDestinationsAndWorkerReturns(t *testing.T) {
	lead, peer := settingMember(t, "lead"), settingMember(t, "peer")
	review, build := settingWorker(t, "lead", "review"), settingWorker(t, "lead", "build")
	other, orphan := settingWorker(t, "peer", "other"), settingWorker(t, "absent", "unused")
	human := NodeID{Kind: KindHuman, Name: "human"}
	worker := NodeID{Kind: KindWorker, Name: "lead/review"}
	if got := review.ID(); got != worker || got.String() != "worker:lead/review" {
		t.Fatalf("review ID = %+v, want worker:lead/review", got)
	}
	defined := []Edge{
		{From: human, To: lead.ID()}, {From: lead.ID(), To: peer.ID()},
		{From: lead.ID(), To: human}, {From: peer.ID(), To: human},
	}
	graph := NewGraph([]MemberNode{lead, peer}, []WorkerSlot{review, other, build, orphan}, defined)
	for id, want := range map[NodeID]Node{human: Human{}, lead.ID(): lead, worker: review} {
		if got, ok := graph.Node(id); !ok || got != want {
			t.Errorf("Node(%v) = %v, %t, want %v", id, got, ok, want)
		}
	}
	if got, ok := graph.Member("peer"); !ok || got != peer {
		t.Errorf("Member(peer) = %+v, %t, want %+v", got, ok, peer)
	}
	if got := graph.DefinedDestinations("lead"); !slices.Equal(got, []NodeID{peer.ID(), human}) {
		t.Errorf("defined destinations = %v, want peer then human", got)
	}
	if got := graph.WorkersFor("lead"); !slices.Equal(got, []WorkerSlot{review, build}) {
		t.Errorf("lead worker slots = %v, want review then build", got)
	}
	want := []Edge{{From: lead.ID(), To: peer.ID()}, {From: lead.ID(), To: human},
		{From: lead.ID(), To: worker}, {From: lead.ID(), To: build.ID()}}
	if got := graph.Out(lead.ID()); !slices.Equal(got, want) {
		t.Errorf("out of lead = %v, want %v", got, want)
	}
	if got := graph.Out(worker); !slices.Equal(got, []Edge{{From: worker, To: lead.ID()}}) {
		t.Errorf("out of worker = %v, want only the hiring member", got)
	}
	if got := graph.Out(orphan.ID()); len(got) != 0 {
		t.Errorf("orphan worker has outgoing edges: %v", got)
	}
	if !graph.ReachesHuman() {
		t.Error("graph with explicit edges to human must reach human")
	}
}

func TestGraphCombinesEndpointLoopDuplicateAndWorkerProblems(t *testing.T) {
	lead := settingMember(t, "lead")
	human := NodeID{Kind: KindHuman, Name: "human"}
	again := Edge{From: lead.ID(), To: human}
	unknown := Edge{From: NodeID{Kind: KindMember, Name: "absent"}, To: NodeID{Kind: KindMember, Name: "missing"}}
	graph := NewGraph([]MemberNode{lead}, []WorkerSlot{settingWorker(t, "absent", "review")}, []Edge{
		{From: human, To: lead.ID()}, again, unknown, {From: lead.ID(), To: lead.ID()}, again,
	})
	want := []Problem{
		{Sev: Error, Field: "turns", Key: "error.graph_edge_from", Args: []any{"absent -> missing", "absent"}},
		{Sev: Error, Field: "turns", Key: "error.graph_edge_to", Args: []any{"absent -> missing", "missing"}},
		{Sev: Error, Field: "turns", Key: "error.graph_self_loop", Args: []any{"lead -> lead"}},
		{Sev: Error, Field: "turns", Key: "error.graph_edge_twice", Args: []any{"lead -> human"}},
		{Sev: Error, Field: "workers[0].from", Key: "error.graph_worker_from", Args: []any{"absent"}},
	}
	if got := graph.Check(); !reflect.DeepEqual(got, want) {
		t.Fatalf("Check() = %+v, want %+v", got, want)
	}
}

func TestGraphChecksHowTheTurnReachesAndReturnsToHuman(t *testing.T) {
	lead, loop := settingMember(t, "lead"), settingMember(t, "loop")
	next, island := settingMember(t, "next"), settingMember(t, "island")
	human := NodeID{Kind: KindHuman, Name: "human"}
	graph := NewGraph([]MemberNode{lead, loop, next, island}, nil, []Edge{
		{From: human, To: lead.ID()}, {From: lead.ID(), To: human}, {From: lead.ID(), To: loop.ID()},
		{From: loop.ID(), To: next.ID()}, {From: next.ID(), To: loop.ID()}, {From: island.ID(), To: lead.ID()},
	})
	want := []Problem{
		{Sev: Error, Field: "node:loop", Key: "error.graph_member_no_way_back", Args: []any{"loop", "loop", "loop", "lead"}},
		{Sev: Error, Field: "node:next", Key: "error.graph_member_no_way_back", Args: []any{"next", "next", "next", "lead"}},
		{Sev: Error, Field: "node:island", Key: "error.graph_member_unreached", Args: []any{"island", "island", "lead", "island"}},
	}
	if got := graph.Check(); !reflect.DeepEqual(got, want) {
		t.Fatalf("Check() = %+v, want %+v", got, want)
	}

	blocked := NewGraph([]MemberNode{lead}, nil, nil)
	want = []Problem{
		{Sev: Error, Field: "node:human", Key: "error.graph_human_no_turn", Args: []any{"lead"}},
		{Sev: Error, Field: "node:lead", Key: "error.graph_member_no_turn", Args: []any{"lead", "lead", "lead", "human"}},
		{Sev: Error, Field: "node:human", Key: "error.graph_no_turn_reaches_human", Args: []any{"lead"}},
	}
	if blocked.ReachesHuman() {
		t.Error("a graph without edges cannot reach human")
	}
	if got := blocked.Check(); !reflect.DeepEqual(got, want) {
		t.Fatalf("Check() on blocked graph = %+v, want %+v", got, want)
	}
}

func TestEdgeRenameKeepsOtherKindsAndRewritesBothEnds(t *testing.T) {
	old, next := NodeID{Kind: KindMember, Name: "lead"}, NodeID{Kind: KindMember, Name: "guide"}
	worker := NodeID{Kind: KindWorker, Name: "lead/review"}
	edges := []Edge{{From: old, To: worker}, {From: worker, To: old}, {From: old, To: old}}
	want := []Edge{{From: next, To: worker}, {From: worker, To: next}, {From: next, To: next}}
	for i, edge := range edges {
		if got := edge.RenameMember("lead", "guide"); got != want[i] {
			t.Errorf("RenameMember(%v) = %v, want %v", edge, got, want[i])
		}
	}
}
