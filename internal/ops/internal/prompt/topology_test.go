package prompt

import (
	"slices"
	"testing"

	"github.com/aq2bq/hergy/internal/settings"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/settings/definitionyaml"
)

func TestPromptProjectsDefinitionTurnsAndWorkerSlotsInOrder(t *testing.T) {
	lead, _ := domainname.ParseMemberName("lead")
	peer, _ := domainname.ParseMemberName("peer")
	purposeA, _ := domainname.ParsePurpose("review")
	purposeB, _ := domainname.ParsePurpose("plan")
	members := []settings.MemberNode{{Name: lead, Role: "guide"}, {Name: peer, Role: "builder"}}
	slots := []settings.WorkerSlot{
		{From: "lead", Purpose: purposeA, Profile: "quick"},
		{From: "peer", Purpose: purposeA, Profile: "slow"},
		{From: "lead", Purpose: purposeB, Profile: "steady"},
	}
	turns := []settings.Edge{
		{From: members[0].ID(), To: members[1].ID()},
		{From: members[1].ID(), To: (settings.Human{}).ID()},
		{From: members[0].ID(), To: (settings.Human{}).ID()},
	}
	def := &definitionyaml.File{Definition: settings.Definition{Graph: settings.NewGraph(members, slots, turns)}}
	name, _ := domainname.ParseDefinitionName("demo")
	if got, want := TurnsOf(def, "lead", domainname.DefinitionNames(name)), []TurnPart{{Name: "demo-peer", Role: "builder"}, {}}; !slices.Equal(got, want) {
		t.Errorf("turns = %v, want %v", got, want)
	}
	if got, want := def.Graph.WorkersFor("lead"), []settings.WorkerSlot{slots[0], slots[2]}; !slices.Equal(got, want) {
		t.Errorf("worker slots = %v, want %v", got, want)
	}
}
