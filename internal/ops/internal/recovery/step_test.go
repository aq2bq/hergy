package recovery

import (
	"testing"
	"time"
)

func TestRecoveryStartsOnlyOnDifferentInstance(t *testing.T) {
	now := time.Unix(1000, 0)
	shell := Observation{Member: "demo-lead", Attempt: "old", Presence: Shell}
	var rec Record
	if got := rec.Step("generation", "first", now, []Observation{shell}); got != nil {
		t.Fatal("start without earlier instance")
	}
	if got := rec.Step("generation", "first", now.Add(time.Hour), []Observation{shell}); got != nil {
		t.Fatal("start on unchanged instance")
	}
	if got := rec.Step("generation", "second", now, []Observation{shell}); got != nil {
		t.Fatal("start before grace")
	}
	got := rec.Step("generation", "second", now.Add(ShellGrace), []Observation{shell})
	if got == nil || !rec.Begin(*got, now.Add(ShellGrace)) {
		t.Fatal("restored shell was not claimed")
	}
	if rec.Begin(*got, now.Add(ShellGrace)) || rec.Step("generation", "second", now.Add(ShellGrace), []Observation{shell}) != nil {
		t.Fatal("restart was claimed more than once")
	}
	old := shell
	old.Status = "idle"
	rec.Step("generation", "second", now.Add(ShellGrace), []Observation{old})
	if rec.Members[shell.Member].Kind != Restarting {
		t.Fatal("old attempt settled restart")
	}
}

func TestRecoveryDoesNotRestartLiveMember(t *testing.T) {
	now := time.Unix(1000, 0)
	live := Observation{Member: "demo-lead", Attempt: "a", Presence: Live}
	var rec Record
	rec.Step("generation", "first", now, []Observation{live})
	rec.Step("generation", "second", now, []Observation{live})
	for _, reason := range []Reason{NoClassifier, Resting, Draft, Background, Turn, Question, Unknown} {
		live.On = reason
		if rec.Step("generation", "second", now.Add(ReportGrace), []Observation{live}) != nil {
			t.Fatalf("restarted a live member: %s", reason)
		}
	}
}

func TestRecoveryFailureSchedulesAnotherTryAndEventuallyStops(t *testing.T) {
	now := time.Unix(1000, 0)
	shell := Observation{Member: "demo-lead", Attempt: "old", Presence: Shell}
	var rec Record
	rec.Step("generation", "first", now, []Observation{shell})
	rec.Step("generation", "second", now, []Observation{shell})
	now = now.Add(ShellGrace)
	for i := 1; i <= MaxTries; i++ {
		act := rec.Step("generation", "second", now, []Observation{shell})
		if act == nil || !rec.Begin(*act, now) {
			t.Fatalf("no try %d at %v", i, now)
		}
		now = now.Add(ReportGrace)
		if rec.Step("generation", "second", now, []Observation{shell}) != nil {
			t.Fatalf("started without backoff after %d", i)
		}
		now = now.Add(time.Minute << (i - 1))
	}
	if phase := rec.Members[shell.Member]; phase.Kind != NeedsPerson || phase.On != AttemptsExhausted {
		t.Fatalf("last phase: %+v", phase)
	}
}

func TestPreviouslyEndedMemberStaysEnded(t *testing.T) {
	now := time.Unix(1000, 0)
	off := Observation{Member: "demo-lead", Presence: Exited}
	var rec Record
	rec.Step("generation", "first", now, []Observation{off})
	rec.Step("generation", "first", now.Add(time.Second), []Observation{off})
	rec.Step("generation", "first", now.Add(time.Second+EndGrace), []Observation{off})
	off.Presence = Shell
	rec.Step("generation", "second", now.Add(time.Minute), []Observation{off})
	if rec.Members[off.Member].Kind != Ended {
		t.Fatal("ended member became a recovery target")
	}
}
