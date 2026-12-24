package rexdriver

import (
	"errors"
	"testing"

	"github.com/aq2bq/hergy/internal/staffing"
)

func TestRegisteredAgentRejectsReferencesFromAnotherLaunchInvocationOrPane(t *testing.T) {
	member := stopHookMember(t)
	driver, old, _ := rexClaudeFixture(t, member, true)
	ref := staffing.AgentRef{
		Member: staffing.MemberRef{Launch: driver.generation, Name: member.Name.String()},
		ID:     staffing.InvocationID(old.ID), Pane: staffing.PaneRef(old.BlockID),
	}
	got, err := driver.RegisteredAgent(ref)
	if err != nil || got.Ref != ref || got.Kind != member.Kind {
		t.Fatalf("registered agent = %+v, %v, want %+v", got, err, ref)
	}
	for _, change := range []func(*staffing.AgentRef){
		func(r *staffing.AgentRef) { r.Member.Launch = "old-generation" },
		func(r *staffing.AgentRef) { r.ID = "old-invocation" },
		func(r *staffing.AgentRef) { r.Pane = "old-pane" },
	} {
		stale := ref
		change(&stale)
		if _, err := driver.RegisteredAgent(stale); !errors.Is(err, staffing.ErrRunChanged) {
			t.Errorf("registered stale reference %+v: %v", stale, err)
		}
	}
}
