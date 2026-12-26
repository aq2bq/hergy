package recovery

import (
	"testing"
	"time"
)

func TestRecoveryReleasesClaimWhenWorkerRegistrationIsRemoved(t *testing.T) {
	now := time.Unix(1000, 0).UTC()
	worker := Observation{Agent: testAgent("worker"), Presence: Shell}
	worker.Agent.Member.Name = "worker"
	member := Observation{Agent: testAgent("member"), Presence: Shell}
	ended := Observation{Agent: testAgent("ended"), Presence: Exited}
	ended.Agent.Member.Name = "ended"
	all := []Observation{worker, member, ended}
	launch := worker.Agent.Member.Launch
	var record Record
	record.Step(launch, "old", now, all)
	record.Step(launch, "old", now.Add(EndGrace), all)
	now = now.Add(EndGrace)
	record.Step(launch, "new", now, all)
	now = now.Add(ShellGrace)
	claim := record.Step(launch, "new", now, all)
	if claim == nil || claim.Agent() != worker.Agent || !record.Begin(*claim, now) {
		t.Fatalf("worker did not claim the restart: %+v", claim)
	}

	worker.Presence = Unavailable
	if offer := record.Step(launch, "new", now, []Observation{worker, member, ended}); offer != nil {
		t.Fatalf("a registered worker with an unavailable pane lost its claim: %+v", offer)
	}

	offer := record.Step(launch, "new", now, []Observation{member})
	if offer == nil || offer.Agent() != member.Agent || !record.Begin(*offer, now) {
		t.Fatalf("the remaining member could not claim a restart after the worker was removed: %+v", offer)
	}
	for _, removed := range []Observation{worker, ended} {
		if _, found := record.Members[removed.Member()]; found {
			t.Errorf("recovery kept the removed registration %q", removed.Member())
		}
	}
}

func TestRecoveryStartsSettledWhenAWorkerNameIsRegisteredAgain(t *testing.T) {
	now := time.Unix(1000, 0).UTC()
	old := Observation{Agent: testAgent("old"), Presence: Shell}
	record := Record{Generation: old.Agent.Member.Launch, Instance: "server",
		Members: map[string]Phase{old.Member(): {State: EndedPhase{}, Agent: old.Agent}}}
	record.Step(old.Agent.Member.Launch, "server", now, nil)
	if _, found := record.Members[old.Member()]; found {
		t.Fatal("the removed worker still has a recovery phase")
	}

	newHire := old
	newHire.Agent.ID = "new"
	if offer := record.Step(newHire.Agent.Member.Launch, "server", now, []Observation{newHire}); offer != nil {
		t.Fatal("the new registration received a recovery offer")
	}
	if phase := record.Members[newHire.Member()]; !isRecoveryPhase[SettledPhase](phase) || phase.Agent != newHire.Agent {
		t.Fatalf("the new registration did not start settled: %+v", phase)
	}
}
