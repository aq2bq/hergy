package turntaking

import (
	"testing"
	"time"
)

func TestDirectHumanActivitySurvivesInternalHandoffsAndRestore(t *testing.T) {
	r := newRing()
	check := func(stage string, want bool) {
		t.Helper()
		if got := r.DirectHumanActive(); got != want {
			t.Errorf("%s: active = %t, want %t", stage, got, want)
		}
		instance, err := Restore(r.Record())
		if err != nil {
			t.Fatal(err)
		}
		if got := instance.DirectHumanActive(); got != want {
			t.Errorf("%s after restore: active = %t, want %t", stage, got, want)
		}
	}
	when := func(seconds int) time.Time { return at.Add(time.Duration(seconds) * time.Second) }
	check("new instance", false)
	input := sampleTeamMessage(t, r.dev)
	r.ReceiveTeamMessage(input)
	check("received team message", false)
	r.recordTell(FromOutside(Human), r.spec.Party(), "external", when(1), false)
	r.recordTell(FromOutside(OutsideUnidentified), r.spec.Party(), "external", when(2), false)
	r.start(r.spec, when(3))
	check("external tells", false)

	r.start(r.lead, when(4))
	check("direct input", true)
	r.tell(r.lead, r.spec, when(5))
	r.stop(r.lead, 1, when(6), "delegated")
	r.stop(r.spec, 1, when(7), "closed earlier work")
	r.start(r.spec, when(8))
	r.tell(r.spec, r.lead, when(9))
	r.stop(r.spec, 2, when(10), "returned")
	r.start(r.lead, when(11))
	check("round trip through a member", true)
	r.recordTell(r.lead.Party(), FromOutside(Human), "", when(12), false)
	check("tell human before the completion", false)
	r.stop(r.lead, 2, when(13), "human reply")
	check("completed return", false)

	r.start(r.lead, when(14))
	check("another direct input", true)
	input.At = when(15)
	r.ReceiveTeamMessage(input)
	check("new team input while still boxed", false)

	r.stop(r.lead, 3, when(16), "done")
	r.start(r.lead, when(17))
	check("direct input after team input", true)
	r.recordTell(r.lead.Party(), OutsideMember(input.Address, input.Sender), "", when(18), false)
	check("tell another team", false)
}

func TestEarlierTeamTellDoesNotEndLaterDirectInput(t *testing.T) {
	r := newRing()
	input := sampleTeamMessage(t, r.lead)
	r.start(r.lead, at)
	r.recordTell(r.lead.Party(), OutsideMember(input.Address, input.Sender), "", at.Add(time.Second), false)
	r.start(r.spec, at.Add(2*time.Second))
	r.stop(r.lead, 1, at.Add(3*time.Second), "earlier tell")
	if !r.DirectHumanActive() {
		t.Fatal("late completion ended direct input that started after the team tell")
	}
}

func TestOutsideTellEndsEarlierDirectHumanDialogue(t *testing.T) {
	for _, tc := range []struct {
		name   string
		sender Outside
		legacy bool
	}{
		{name: "unregistered pane", sender: OutsideUnidentified},
		{name: "human tell", sender: Human},
		{name: "legacy opening", sender: OutsideUnidentified, legacy: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRing()
			r.start(r.lead, at)
			requireResult[restedOutcome](t, r.stop(r.lead, 1, at.Add(time.Second), "direct reply"))
			if !r.DirectHumanActive() {
				t.Fatal("rested turn did not retain direct dialogue")
			}
			arrival := at.Add(2 * time.Second)
			if tc.legacy {
				h := r.newHandoff(FromOutside(tc.sender), r.lead.Party())
				h.legacyOpenedAt = &arrival
			} else {
				r.recordTell(FromOutside(tc.sender), r.lead.Party(), "external tell", arrival, false)
			}
			if r.DirectHumanActive() {
				t.Error("outside tell retained a stale direct dialogue")
			}
			restored, err := Restore(r.Record())
			if err != nil {
				t.Fatal(err)
			}
			if restored.DirectHumanActive() {
				t.Error("restored outside tell retained a stale direct dialogue")
			}
		})
	}
}
