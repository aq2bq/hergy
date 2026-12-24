package prompt

import (
	"slices"
	"testing"

	"github.com/aq2bq/hergy/internal/definition"
	domainname "github.com/aq2bq/hergy/internal/domain/name"
)

func TestPromptProjectsDefinitionTurnsAndWorkerSlotsInOrder(t *testing.T) {
	lead, _ := domainname.ParseMemberName("lead")
	peer, _ := domainname.ParseMemberName("peer")
	purposeA, _ := domainname.ParsePurpose("review")
	purposeB, _ := domainname.ParsePurpose("plan")
	members := []definition.MemberNode{{Name: lead, Role: "guide"}, {Name: peer, Role: "builder"}}
	slots := []definition.WorkerNode{
		{From: "lead", Purpose: purposeA, Profile: "quick"},
		{From: "peer", Purpose: purposeA, Profile: "slow"},
		{From: "lead", Purpose: purposeB, Profile: "steady"},
	}
	turns := []definition.Edge{
		{From: members[0].ID(), To: members[1].ID()},
		{From: members[1].ID(), To: (definition.Human{}).ID()},
		{From: members[0].ID(), To: (definition.Human{}).ID()},
	}
	def := &definition.Definition{Graph: definition.NewGraph(members, slots, turns)}
	name, _ := domainname.ParseDefinitionName("demo")
	if got, want := TurnsOf(def, "lead", domainname.DefinitionNames(name)), []TurnPart{{Name: "demo-peer", Role: "builder"}, {}}; !slices.Equal(got, want) {
		t.Errorf("turns = %v, want %v", got, want)
	}
	if got, want := WorkersOf(def, "lead"), []WorkerPair{{Purpose: "review", Profile: "quick"}, {Purpose: "plan", Profile: "steady"}}; !slices.Equal(got, want) {
		t.Errorf("worker slots = %v, want %v", got, want)
	}
}
