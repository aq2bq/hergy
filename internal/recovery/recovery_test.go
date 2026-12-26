package recovery

import (
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/staffing"
)

func TestRecoveryStartsOnlyOnDifferentInstance(t *testing.T) {
	now := time.Unix(1000, 0)
	shell := Observation{Agent: testAgent("old"), Presence: Shell}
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
	old.Report = ReadyReport
	rec.Step("generation", "second", now.Add(ShellGrace), []Observation{old})
	if !isRecoveryPhase[RestartingPhase](rec.Members[shell.Member()]) {
		t.Fatal("old attempt settled restart")
	}
}

func TestRecoveryDoesNotRestartLiveMember(t *testing.T) {
	now := time.Unix(1000, 0)
	live := Observation{Agent: testAgent("a"), Presence: Live}
	var rec Record
	rec.Step("generation", "first", now, []Observation{live})
	rec.Step("generation", "second", now, []Observation{live})
	for _, reason := range []Reason{NoClassifier, Resting, UnsentText, BackgroundTask, TurnRunning, Question, CannotTellIdle} {
		live.On = reason
		if rec.Step("generation", "second", now.Add(ReportGrace), []Observation{live}) != nil {
			t.Fatalf("restarted a live member: %s", reason)
		}
	}
}

func TestRecoveryFailureSchedulesAnotherTryAndEventuallyStops(t *testing.T) {
	now := time.Unix(1000, 0)
	shell := Observation{Agent: testAgent("old"), Presence: Shell}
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
	if phase := rec.Members[shell.Member()]; !isRecoveryPhase[NeedsPersonPhase](phase) || phase.Reason() != AttemptsExhausted {
		t.Fatalf("last phase: %+v", phase)
	}
}

func TestPreviouslyEndedMemberStaysEnded(t *testing.T) {
	now := time.Unix(1000, 0)
	off := Observation{Agent: testAgent(""), Presence: Exited}
	var rec Record
	rec.Step("generation", "first", now, []Observation{off})
	rec.Step("generation", "first", now.Add(time.Second), []Observation{off})
	rec.Step("generation", "first", now.Add(time.Second+EndGrace), []Observation{off})
	off.Presence = Shell
	rec.Step("generation", "second", now.Add(time.Minute), []Observation{off})
	if !isRecoveryPhase[EndedPhase](rec.Members[off.Member()]) {
		t.Fatal("ended member became a recovery target")
	}
}

func TestRecoveryPicksUpLateObservation(t *testing.T) {
	start := time.Unix(1000, 0)
	member := Observation{Agent: testAgent("old"), Presence: Unavailable}
	var rec Record
	rec.Step("generation", "first", start, []Observation{member})
	rec.Step("generation", "second", start, []Observation{member})
	late := start.Add(2 * ReportGrace)
	rec.Step("generation", "second", late, []Observation{member})
	if phase := rec.Members[member.Member()]; !isRecoveryPhase[NeedsPersonPhase](phase) || phase.Reason() != NoObservation {
		t.Fatalf("missing observation: %+v", phase)
	}
	member.Presence = Shell
	if req := rec.Step("generation", "second", late.Add(time.Second), []Observation{member}); req == nil {
		t.Fatal("returning shell was not picked up")
	}
}

func TestRecoveryRestartsMemberExitedAfterInstanceChanged(t *testing.T) {
	start := time.Unix(1000, 0)
	member := Observation{Agent: testAgent("old"), Presence: Live, Report: ReadyReport}
	var rec Record
	rec.Step("generation", "first", start, []Observation{member})
	member.Presence, member.Report = Exited, NoReport
	if req := rec.Step("generation", "second", start.Add(time.Second), []Observation{member}); req != nil {
		t.Fatal("started before grace")
	}
	if req := rec.Step("generation", "second", start.Add(time.Second+ShellGrace), []Observation{member}); req == nil {
		t.Fatal("member exited after server restart was not picked up")
	}
}

func TestRecoveryRecordsLiveMemberWithoutStatusAsNeedsPerson(t *testing.T) {
	start := time.Unix(1000, 0)
	member := Observation{Agent: testAgent("old"), Presence: Live}
	var rec Record
	rec.Step("generation", "first", start, []Observation{member})
	rec.Step("generation", "second", start, []Observation{member})
	req := rec.Step("generation", "second", start.Add(ReportGrace), []Observation{member})
	if phase := rec.Members[member.Member()]; req != nil || !isRecoveryPhase[NeedsPersonPhase](phase) || phase.Reason() != CannotTellIdle {
		t.Fatalf("live member produced request %v and phase %+v", req, phase)
	}
}

func TestRecoveryWaitsForContinuousRestAndQuietTerminal(t *testing.T) {
	start := time.Unix(1000, 0)
	o := Observation{Agent: testAgent("one"), Presence: Live, On: Resting,
		PID: 11, LastInput: start.Add(-QuietTerminal)}
	var r Record
	step := func(at time.Time) *Request { return r.Step("generation", "new", at, []Observation{o}) }
	r.Step("generation", "old", start, []Observation{o})
	if req := step(start); req != nil {
		t.Fatal("first resting observation triggered restart")
	}
	o.On = UnsentText
	if req := step(start.Add(10 * time.Second)); req != nil || r.Members[o.Member()].Reason() != UnsentText {
		t.Fatalf("draft result = %+v, record = %+v", req, r.Members[o.Member()])
	}
	o.On = Resting
	o.LastInput = start.Add(18 * time.Second)
	step(start.Add(19 * time.Second))
	if req := step(start.Add(19*time.Second + RestingGrace)); req != nil || r.Members[o.Member()].Reason() != RecentInput {
		t.Fatalf("recent input result = %+v, record = %+v", req, r.Members[o.Member()])
	}
	if req := step(o.LastInput.Add(QuietTerminal)); req == nil {
		t.Fatal("quiet and resting terminal did not qualify")
	}
}

func TestRecoveryDoesNotCarryTheRestTimerToAnotherProcess(t *testing.T) {
	start := time.Unix(1000, 0)
	o := Observation{Agent: testAgent("one"), Presence: Live, On: Resting,
		PID: 11, LastInput: start.Add(-QuietTerminal)}
	var r Record
	r.Step("generation", "old", start, []Observation{o})
	r.Step("generation", "new", start, []Observation{o})
	o.PID = 12
	if req := r.Step("generation", "new", start.Add(RestingGrace), []Observation{o}); req != nil {
		t.Fatal("replacement process inherited a resting observation")
	}
	o.LastInput = time.Time{}
	if req := r.Step("generation", "new", start.Add(2*RestingGrace), []Observation{o}); req != nil {
		t.Fatal("terminal with unknown atime qualified")
	}
}

func TestRecoveryWaitsForContinuousUnclearScreenAndResumes(t *testing.T) {
	for _, unclear := range []Reason{CannotTellIdle, NoObservation} {
		t.Run(string(unclear), func(t *testing.T) {
			start := time.Unix(1000, 0)
			o := Observation{Agent: testAgent("old"), Presence: Live, PID: 11,
				On: UnsentText, LastInput: start.Add(-QuietTerminal)}
			var r Record
			r.Step("generation", "old", start, []Observation{o})
			step := func(after time.Duration) Phase {
				if req := r.Step("generation", "new", start.Add(after), []Observation{o}); req != nil {
					t.Fatalf("unexpected restart at %s", after)
				}
				return r.Members[o.Member()]
			}
			step(0)
			o.On = unclear
			if p := step(91 * time.Second); !isRecoveryPhase[WaitingPhase](p) || p.Reason() != unclear {
				t.Fatalf("first unclear screen: %+v", p)
			}
			o.On = Resting
			if p := step(92 * time.Second); !isRecoveryPhase[WaitingPhase](p) || p.Reason() != Resting {
				t.Fatalf("readable screen after one unclear observation: %+v", p)
			}
			o.On = unclear
			step(93 * time.Second)
			if p := step(93*time.Second + ReportGrace - time.Second); !isRecoveryPhase[WaitingPhase](p) {
				t.Fatalf("gave up before a full grace period: %+v", p)
			}
			if p := step(93*time.Second + ReportGrace); !isRecoveryPhase[NeedsPersonPhase](p) || p.Reason() != unclear {
				t.Fatalf("persistently unclear screen: %+v", p)
			}
			o.On = Resting
			readable := 94*time.Second + ReportGrace
			if p := step(readable); !isRecoveryPhase[WaitingPhase](p) || p.Reason() != Resting {
				t.Fatalf("readable screen after giving up: %+v", p)
			}
			step(readable + RestingGrace - time.Second)
			if req := r.Step("generation", "new", start.Add(readable+RestingGrace), []Observation{o}); req == nil {
				t.Fatal("did not resume normal waiting and restart")
			}
		})
	}
}

func TestRecoveryWaitsForTheReplacementReportAcrossTwoAttempts(t *testing.T) {
	at := time.Unix(1000, 0)
	o := Observation{Agent: testAgent("original"), Presence: Live, Report: ReadyReport}
	var r Record
	r.Step("generation", "old", at, []Observation{o})
	o.Presence, o.Report = Exited, NoReport
	step := func(offset time.Duration) *Request {
		return r.Step("generation", "new", at.Add(offset), []Observation{o})
	}
	step(0)
	first := step(ShellGrace)
	if first == nil || !r.Begin(*first, at.Add(ShellGrace)) {
		t.Fatal("first replacement was not claimed")
	}
	o.Presence, o.Report = Live, ReadyReport
	if req := step(ShellGrace + time.Second); req != nil || !r.RestartInProgress() {
		t.Fatal("the original invocation's report completed the replacement")
	}
	o.Agent.ID, o.Presence, o.Report = "first-replacement", Exited, NoReport
	deadline := ShellGrace + ReportGrace
	step(deadline)
	if req := step(deadline + time.Minute - time.Second); req != nil {
		t.Fatal("replacement qualified before backoff ended")
	}
	secondAt := deadline + time.Minute
	second := step(secondAt)
	if second == nil || second.Agent().ID != o.Agent.ID || !r.Begin(*second, at.Add(secondAt)) {
		t.Fatal("second replacement did not address the current invocation")
	}
	o.Agent.ID, o.Presence, o.Report = "second-replacement", Live, ReadyReport
	if req := step(secondAt + time.Second); req != nil || !isRecoveryPhase[SettledPhase](r.Members[o.Member()]) {
		t.Fatalf("the second replacement's report did not settle recovery: %+v", r.Members[o.Member()])
	}
}

func testAgent(id string) staffing.AgentRef {
	return staffing.AgentRef{Member: staffing.MemberRef{Launch: "generation", Name: "demo-lead"}, ID: staffing.InvocationID(id), Pane: "pane"}
}

func TestRecoveryRestingGapStartsNewInterval(t *testing.T) {
	for _, gap := range []struct {
		name    string
		replace func(Observation) []Observation
	}{
		{"process not read", func(o Observation) []Observation {
			o.Presence = Unavailable
			return []Observation{o}
		}},
		{"classifier not read", func(o Observation) []Observation {
			o.On = NoClassifier
			return []Observation{o}
		}},
		{"screen unreadable", func(o Observation) []Observation {
			o.On = NoObservation
			return []Observation{o}
		}},
		{"same PID reused", func(o Observation) []Observation {
			o.Started = o.Started.Add(time.Second)
			return []Observation{o}
		}},
	} {
		t.Run(gap.name, func(t *testing.T) {
			at := time.Unix(1000, 0)
			resting := Observation{Agent: testAgent("old"), Presence: Live, On: Resting, PID: 11,
				Started: at.Add(-time.Hour), LastInput: at.Add(-QuietTerminal)}
			var record Record
			record.Step("generation", "old", at, []Observation{resting})
			record.Step("generation", "new", at, []Observation{resting})
			missing := gap.replace(resting)
			if req := record.Step("generation", "new", at.Add(RestingGrace-time.Second), missing); req != nil {
				t.Fatal("an observation that ended the interval authorized a replacement")
			}
			if gap.name == "same PID reused" {
				resting.Started = missing[0].Started
			}
			resumed := at.Add(RestingGrace)
			if req := record.Step("generation", "new", resumed, []Observation{resting}); req != nil {
				t.Fatal("replacement inherited the previous interval")
			}
			if req := record.Step("generation", "new", resumed.Add(RestingGrace), []Observation{resting}); req == nil {
				t.Fatal("a fresh resting interval did not allow a replacement")
			}
		})
	}
}

func TestExitDispositionRequiresStaffingExitForTheRegisteredAgent(t *testing.T) {
	at := time.Unix(1000, 0)
	ref := testAgent("original")
	launch := staffing.Restore(staffing.Registration{Ref: ref.Member.Launch,
		Invocations: map[string]staffing.Invocation{ref.Member.Name: {ID: ref.ID, Label: ref.Member.Name, Pane: ref.Pane}}})
	exit, ok := launch.ObserveAgentExit(ref)
	if !ok || !exit.Valid() {
		t.Fatal("Staffing did not recognize the exited agent")
	}
	stale := ref
	stale.ID = "other"
	if _, ok := launch.ObserveAgentExit(stale); ok {
		t.Fatal("Staffing admitted an exit for an unregistered invocation")
	}

	var ordinary Record
	ordinary.Step(ref.Member.Launch, "original", at, []Observation{{Agent: ref, Presence: Exited}})
	if _, ok := ordinary.ExitDisposition(exit); ok {
		t.Fatal("exit disposition issued before the exit grace period")
	}
	ordinary.Step(ref.Member.Launch, "original", at.Add(EndGrace), []Observation{{Agent: ref, Presence: Exited}})
	if got, ok := ordinary.ExitDisposition(exit); !ok || !got.Valid() || got.ReplacementPending() {
		t.Fatalf("ordinary exit: %+v, %v", got, ok)
	}

	var interrupted Record
	interrupted.Step(ref.Member.Launch, "original", at, []Observation{{Agent: ref, Presence: Live, Report: ReadyReport}})
	interrupted.Step(ref.Member.Launch, "new", at.Add(time.Second), []Observation{{Agent: ref, Presence: Exited}})
	if got, ok := interrupted.ExitDisposition(exit); !ok || !got.Valid() || !got.ReplacementPending() || got.Agent() != ref {
		t.Fatalf("exit during recovery: %+v, %v", got, ok)
	}
	if got, ok := interrupted.ExitDisposition(staffing.AgentExited{}); ok || got.Valid() {
		t.Fatal("zero exit notice produced a disposition")
	}
}

func TestRecoveryReconnectStartsNewRestingInterval(t *testing.T) {
	at := time.Unix(1000, 0)
	o := Observation{Agent: testAgent("old"), Presence: Live, On: Resting, PID: 11,
		LastInput: at.Add(-QuietTerminal)}
	var record Record
	record.Step("generation", "old", at, []Observation{o})
	record.Step("generation", "new", at, []Observation{o})
	if record.ObservationInterrupted("other") || !record.ObservationInterrupted("generation") || record.ObservationInterrupted("generation") {
		t.Fatal("a disconnect should end the resting interval once")
	}
	if req := record.Step("generation", "new", at.Add(RestingGrace), []Observation{o}); req != nil {
		t.Fatal("reconnecting to the same server inherited the previous interval")
	}
	if req := record.Step("generation", "new", at.Add(2*RestingGrace), []Observation{o}); req == nil {
		t.Fatal("the new interval did not qualify")
	}
}

func isRecoveryPhase[T PhaseState](phase Phase) bool {
	_, ok := phase.State.(T)
	return ok
}
