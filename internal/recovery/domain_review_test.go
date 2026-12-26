package recovery

import (
	"reflect"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/staffing"
)

func TestP4LiveWithEmptyStatusQualifiesAtTwentySeconds(t *testing.T) {
	start := time.Unix(1000, 0)
	agent := testAgent("old")
	pane := PaneObservation{Pane: agent.Pane, Presence: Live, State: Resting, PID: 42,
		LastInput: start.Add(-QuietTerminal), Started: start.Add(-time.Hour)}
	observed := []Observation{{Agent: agent, Presence: Live, On: Resting, PID: pane.PID,
		LastInput: pane.LastInput, Started: pane.Started}}
	var r Record
	r.Step(agent.Member.Launch, "old", start, observed)
	for _, elapsed := range []time.Duration{0, 5 * time.Second, 10 * time.Second, 15 * time.Second, 20*time.Second - time.Nanosecond} {
		if offer := r.Step(agent.Member.Launch, "new", start.Add(elapsed), observed); offer != nil {
			t.Fatalf("P4 offered a replacement after %v", elapsed)
		}
	}
	now := start.Add(20 * time.Second)
	offer := r.Step(agent.Member.Launch, "new", now, observed)
	if offer == nil || offer.Agent() != agent || !r.MayClaim(offer, pane, now) {
		t.Fatalf("P4 did not offer a claim after 20 seconds: %+v", offer)
	}
}

func TestPermissionQuestionBreaksRestAndKeepsMessagesHeld(t *testing.T) {
	start := time.Unix(1000, 0)
	agent := testAgent("old")
	o := Observation{Agent: agent, Presence: Live, PID: 42, On: Resting, LastInput: start.Add(-QuietTerminal)}
	var r Record
	r.Step(agent.Member.Launch, "old", start, []Observation{o})
	r.Step(agent.Member.Launch, "new", start, []Observation{o})
	o.Report = PermissionReport
	now := start.Add(RestingGrace - time.Second)
	offer := r.Step(agent.Member.Launch, "new", now, []Observation{o})
	if p := r.Members[o.Member()]; offer != nil || !isRecoveryPhase[WaitingPhase](p) || p.Reason() != Question || p.State.(WaitingPhase).Rest != nil {
		t.Fatalf("question gave offer %+v and phase %+v", offer, p)
	}
	if !r.RecipientDisposition("new", agent, nil).ReplacementPending() {
		t.Fatal("Recovery stopped holding messages during the question")
	}
	o.Report = NoReport
	now = now.Add(2 * time.Second)
	for _, elapsed := range []time.Duration{0, RestingGrace - time.Nanosecond} {
		if offer := r.Step(agent.Member.Launch, "new", now.Add(elapsed), []Observation{o}); offer != nil {
			t.Fatalf("question time counted toward rest at %s", elapsed)
		}
	}
	if offer := r.Step(agent.Member.Launch, "new", now.Add(RestingGrace), []Observation{o}); offer == nil {
		t.Fatal("a new full resting interval did not qualify")
	}
}

func TestRexRestoreKeepsTheRegisteredInvocation(t *testing.T) {
	start := time.Unix(1000, 0)
	agent := testAgent("same-invocation")
	o := Observation{Agent: agent, Presence: Live, Report: ReadyReport}
	var r Record
	r.Step(agent.Member.Launch, "old", start, []Observation{o})
	o.Report, o.On = NoReport, BackgroundTask
	r.Step(agent.Member.Launch, "new", start, []Observation{o})
	o.Report = ReadyReport
	offer := r.Step(agent.Member.Launch, "new", start.Add(time.Second), []Observation{o})
	if p := r.Members[o.Member()]; offer != nil || !isRecoveryPhase[SettledPhase](p) || p.State.(SettledPhase).Outcome != Restored || p.Agent != agent ||
		len(r.Restarts) != 0 || r.RecipientDisposition("new", agent, nil).ReplacementPending() {
		t.Fatalf("Rex restore: offer = %+v, phase = %+v, restarts = %v", offer, p, r.Restarts)
	}
}

func TestMissingConversationRecordNeverSelectsAnAlternative(t *testing.T) {
	for _, tc := range []struct {
		name         string
		canResume    bool
		check        staffing.ConversationCheck
		want         Reason
		alternatives []string
	}{
		{"missing", true, staffing.CheckConversation("conversation", staffing.ConversationMissing), MissingConversation, []string{"other"}},
		{"no reference", true, staffing.ConversationCheck{}, NoConversation, nil},
		{"driver cannot resume", false, staffing.CheckConversation("conversation", staffing.ConversationStored), NoConversation, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			record, launch, claim, pane, _ := recoveryApprovalFixture(t, Exited)
			if record.PrepareConversation(claim, tc.canResume, tc.check, []string{"other"}) {
				t.Fatal("unusable conversation was approved")
			}
			p := record.Members[claim.Member()]
			if !isRecoveryPhase[NeedsPersonPhase](p) || p.Reason() != tc.want || p.State.(NeedsPersonPhase).Cause.(ConversationUnavailable).Conversation != tc.check.Ref() ||
				!slices.Equal(p.State.(NeedsPersonPhase).Cause.(ConversationUnavailable).Alternatives, tc.alternatives) || len(record.Restarts) != 0 {
				t.Fatalf("unusable conversation: %+v, restarts = %v", p, record.Restarts)
			}
			active, _ := launch.CurrentAgent(claim.Agent())
			request, _ := launch.RequestReplacement(active.Ref, "")
			approval := record.ApproveReplacement(claim, active, request, pane, tc.check, active.Conversation.Active())
			if _, err := approval.Begin(launch, "next", active.Kind); err == nil {
				t.Fatal("unusable conversation was allowed to replace the agent")
			}
		})
	}
}

func TestPreflightReadFailuresConsumeBoundedAttempts(t *testing.T) {
	start := time.Unix(1000, 0)
	agent := testAgent("original")
	observed := []Observation{{Agent: agent, Presence: Exited}}
	var r Record
	r.Step(agent.Member.Launch, "old", start, observed)
	r.Step(agent.Member.Launch, "new", start, observed)
	now := start.Add(ShellGrace)
	for i := 1; i <= MaxTries; i++ {
		offer := r.Step(agent.Member.Launch, "new", now, observed)
		if offer == nil || !r.Begin(*offer, now) {
			t.Fatalf("missing attempt %d", i)
		}
		r.Retry(offer.Member(), now)
		if p := r.Members[offer.Member()]; p.Try != i || len(r.Restarts) != 0 || p.MissedEveryReport() {
			t.Fatalf("preparation failure counted a launch without a report: %+v, restarts = %v", p, r.Restarts)
		}
		if i < MaxTries {
			now = now.Add(time.Minute << (i - 1))
			if late := r.Step(agent.Member.Launch, "new", now.Add(-time.Nanosecond), observed); late != nil {
				t.Fatal("retry bypassed backoff")
			}
		}
	}
	if p := r.Members[agent.Member.Name]; !isRecoveryPhase[NeedsPersonPhase](p) || p.Reason() != AttemptsExhausted || !p.KnowsReportsMissed {
		t.Fatalf("exhausted preparation phase = %+v", p)
	}
}

func TestReadyStatusHidesRecordedRecoveryText(t *testing.T) {
	agent := testAgent("old")
	for _, p := range []Phase{
		{State: CheckingPhase{}}, {State: WaitingPhase{LiveReading: LiveReading{Reason: WaitingReason(BackgroundTask)}}}, {State: RestartingPhase{}},
		{State: NeedsPersonPhase{Cause: ConversationUnavailable{Reason: NeedsPersonReason(MissingConversation)}}}, {State: NeedsPersonPhase{Cause: ConversationUnavailable{Reason: NeedsPersonReason(NoConversation)}}},
		{State: NeedsPersonPhase{Cause: AttemptsExhaustedCause{}}}, {State: NeedsPersonPhase{Cause: ObservationUnavailable{Reading: LiveReading{Reason: WaitingReason(CannotTellIdle)}}}}, {State: NeedsPersonPhase{Cause: ObservationUnavailable{Reading: LiveReading{Reason: WaitingReason(NoObservation)}}}},
	} {
		r := Record{Members: map[string]Phase{agent.Member.Name: p}}
		if _, show := r.StatusFor(agent.Member.Name, ReadyReport); show {
			t.Errorf("ready report displayed %T/%s", p.State, p.Reason())
		}
		for _, status := range []Report{NoReport, PermissionReport, UnreadyReport} {
			if got, show := r.StatusFor(agent.Member.Name, status); !show || reflect.TypeOf(got.State) != reflect.TypeOf(p.State) || got.Reason() != p.Reason() {
				t.Errorf("unready report %v did not display %T/%s: %+v, %t", status, p.State, p.Reason(), got, show)
			}
		}
	}
	for _, p := range []Phase{{State: SettledPhase{}}, {State: EndedPhase{}}, {State: NeedsPersonPhase{Cause: UnknownCause{Reason: NeedsPersonReason(UnsentText)}}}} {
		r := Record{Members: map[string]Phase{agent.Member.Name: p}}
		if _, show := r.StatusFor(agent.Member.Name, NoReport); show {
			t.Errorf("status displayed %T/%s", p.State, p.Reason())
		}
	}
}

func TestNextReviewUsesTheEarliestApplicableDeadline(t *testing.T) {
	start := time.Unix(1000, 0)
	at := start.Add(2 * time.Second)
	agent := testAgent("old")
	for _, tc := range []struct {
		name     string
		phase    Phase
		observed Observation
		want     time.Time
	}{
		{"checking shell", Phase{State: CheckingPhase{Since: start}}, Observation{Presence: Shell}, start.Add(ShellGrace)},
		{"checking exited", Phase{State: CheckingPhase{Since: start}}, Observation{Presence: Exited}, start.Add(ShellGrace)},
		{"checking unavailable", Phase{State: CheckingPhase{Since: start}}, Observation{Presence: Unavailable}, start.Add(ReportGrace)},
		{"checking silent live", Phase{State: CheckingPhase{Since: start}}, Observation{Presence: Live}, at.Add(time.Second)},
		{"waiting detailed", Phase{State: WaitingPhase{}}, Observation{Presence: Live, On: UnsentText}, at.Add(time.Second)},
		{"waiting no classifier", Phase{State: WaitingPhase{}}, Observation{Presence: Live, On: NoClassifier}, time.Time{}},
		{"needs person unclear", Phase{State: NeedsPersonPhase{Cause: ObservationUnavailable{Reading: LiveReading{Reason: WaitingReason(CannotTellIdle)}}}}, Observation{Presence: Live, On: CannotTellIdle}, at.Add(time.Second)},
		{"needs person missing conversation", Phase{State: NeedsPersonPhase{Cause: ConversationUnavailable{Reason: NeedsPersonReason(MissingConversation)}}}, Observation{Presence: Live, On: Resting}, time.Time{}},
		{"awaiting replacement", Phase{State: RestartingPhase{Since: start}}, Observation{Presence: Exited}, start.Add(ReportGrace)},
		{"ended", Phase{State: EndedPhase{}}, Observation{Presence: Exited}, time.Time{}},
		{"ordinary exit grace", Phase{State: SettledPhase{ExitSeen: start}}, Observation{Presence: Exited}, start.Add(EndGrace)},
		{"overdue", Phase{State: RestartingPhase{Since: start.Add(-ReportGrace)}}, Observation{Presence: Exited}, at.Add(time.Second)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.observed.Agent = agent
			r := Record{Members: map[string]Phase{agent.Member.Name: tc.phase}}
			if got := r.NextReview([]Observation{tc.observed}, at); !got.Equal(tc.want) {
				t.Fatalf("review = %v, want %v", got, tc.want)
			}
		})
	}
	other := agent
	other.Member.Name = "other"
	r := Record{Members: map[string]Phase{
		agent.Member.Name: {State: CheckingPhase{Since: start}}, other.Member.Name: {State: RestartingPhase{Since: start}},
	}}
	if got := r.NextReview([]Observation{{Agent: other, Presence: Exited}, {Agent: agent, Presence: Exited}}, at); !got.Equal(start.Add(ShellGrace)) {
		t.Fatalf("review did not pick the earliest member deadline: %v", got)
	}
}

func TestReviewOffersTheNextMemberAfterThePaneIsRuledOut(t *testing.T) {
	start := time.Unix(1000, 0)
	first, second := testAgent("first"), testAgent("second")
	second.Member.Name, second.Pane = "other", "second-pane"
	observed := []Observation{{Agent: first, Presence: Exited}, {Agent: second, Presence: Exited}}
	var r Record
	r.Step(first.Member.Launch, "old", start, observed)
	r.Step(first.Member.Launch, "new", start, observed)
	now := start.Add(ShellGrace)
	launch := staffing.Restore(staffing.Registration{Ref: first.Member.Launch, Invocations: map[string]staffing.Invocation{
		first.Member.Name: {ID: first.ID, Pane: first.Pane}, second.Member.Name: {ID: second.ID, Pane: second.Pane},
	}})
	var offered []staffing.AgentRef
	for offer, agent := range r.ReviewCandidates(launch, r.Step(first.Member.Launch, "new", now, observed), observed, now) {
		if agent.Ref != offer.Agent() {
			t.Fatalf("offer %+v resolved to %+v", offer.Agent(), agent.Ref)
		}
		offered = append(offered, offer.Agent())
	}
	if !slices.Equal(offered, []staffing.AgentRef{first, second}) || observed[0].Busy || observed[1].Busy {
		t.Fatalf("offers = %+v, observations = %+v", offered, observed)
	}
}

func TestNeedsLivePaneOnlyWhenTheDetailsCanAdvanceRecovery(t *testing.T) {
	agent := testAgent("old")
	for _, tc := range []struct {
		name       string
		instance   ServerInstance
		generation staffing.LaunchRef
		p          Phase
		presence   Presence
		report     Report
		want       bool
	}{
		{"new server", "new", agent.Member.Launch, Phase{State: SettledPhase{}}, Live, NoReport, true},
		{"waiting on this server", "old", agent.Member.Launch, Phase{State: WaitingPhase{}}, Live, NoReport, true},
		{"unclear on this server", "old", agent.Member.Launch, Phase{State: NeedsPersonPhase{Cause: ObservationUnavailable{Reading: LiveReading{Reason: WaitingReason(CannotTellIdle)}}}}, Live, NoReport, true},
		{"ended on this server", "old", agent.Member.Launch, Phase{State: EndedPhase{}}, Live, NoReport, false},
		{"different launch", "new", "different", Phase{State: WaitingPhase{}}, Live, NoReport, false},
		{"ready", "new", agent.Member.Launch, Phase{State: WaitingPhase{}}, Live, ReadyReport, false},
		{"exited", "new", agent.Member.Launch, Phase{State: WaitingPhase{}}, Exited, NoReport, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := Record{Generation: agent.Member.Launch, Instance: "old", Members: map[string]Phase{agent.Member.Name: tc.p}}
			if got := r.NeedsLivePane(tc.generation, tc.instance, Observation{Agent: agent, Presence: tc.presence, Report: tc.report}); got != tc.want {
				t.Fatalf("needs detailed live observation = %t, want %t", got, tc.want)
			}
		})
	}
}

func TestRecoveryChangesReportTheReturnWithoutAnnouncingPlacement(t *testing.T) {
	start := time.Unix(1000, 0)
	waiting := Phase{State: WaitingPhase{Since: start.Add(time.Second), LiveReading: LiveReading{Reason: WaitingReason(Resting)}}}
	previous := Record{Members: map[string]Phase{"back": waiting}}
	current := Record{Since: start, Members: map[string]Phase{
		"back": {State: SettledPhase{}}, "placing": {State: RestartingPhase{}}, "waiting": {State: WaitingPhase{LiveReading: LiveReading{Reason: WaitingReason(UnsentText)}}},
	}}
	at := start.Add(10 * time.Second)
	got := current.Changes(previous, at, nil, nil)
	if len(got) != 2 || got[0].Member != "back" || !got[0].Back || got[0].Elapsed != 10*time.Second ||
		got[1].Member != "waiting" || got[1].Back || got[1].Current.Reason() != UnsentText {
		t.Fatalf("changes = %+v", got)
	}
	current.Since = time.Time{}
	if got := current.Changes(previous, at, nil, nil); got[0].Elapsed != 9*time.Second {
		t.Fatalf("return without a server change = %s", got[0].Elapsed)
	}
}

func TestSnapshotDetachesStatusAndStorageFromTheWatcher(t *testing.T) {
	record, launch, claim, pane, _ := recoveryApprovalFixture(t, Shell)
	approveRecoveryFixture(t, record, launch, claim, pane)
	p := record.Members[claim.Member()]
	p.State = NeedsPersonPhase{Cause: ConversationUnavailable{Reason: NeedsPersonReason(MissingConversation), Alternatives: []string{"conversation"}}}
	record.Members[claim.Member()] = p
	snapshot := record.Snapshot()
	snapshot.Members[claim.Member()].State.(NeedsPersonPhase).Cause.(ConversationUnavailable).Alternatives[0] = "other"
	delete(snapshot.Members, claim.Member())
	snapshot.Restarts[0].Conversation = "other"
	if p := record.Members[claim.Member()]; !slices.Equal(p.State.(NeedsPersonPhase).Cause.(ConversationUnavailable).Alternatives, []string{"conversation"}) ||
		record.Restarts[0].Conversation != "conversation" || len(snapshot.shellChecks) != 0 || len(record.shellChecks) != 1 {
		t.Fatalf("snapshot and watcher still share state: phase=%+v, restart=%+v, snapshot shell checks=%v", p, record.Restarts, snapshot.shellChecks)
	}
}

func TestRecoveryDoesNotFollowAReusedWorkerName(t *testing.T) {
	start := time.Unix(1000, 0)
	old := testAgent("old")
	old.Member.Hire = staffing.HireRef{At: start.Add(-time.Minute)}
	o := Observation{Agent: old, Presence: Live, On: Resting, PID: 42, LastInput: start.Add(-QuietTerminal)}
	var r Record
	r.Step(old.Member.Launch, "old", start, []Observation{o})
	r.Step(old.Member.Launch, "new", start, []Observation{o})
	if p := r.Members[o.Member()]; p.Agent != old || p.State.(WaitingPhase).Rest == nil {
		t.Fatalf("old hire was not waiting for a rest interval: %+v", p)
	}
	now := start.Add(RestingGrace)
	current := old
	current.ID, current.Pane, current.Member.Hire.At = "current", "current-pane", now
	o.Agent = current
	offer := r.Step(current.Member.Launch, "new", now, []Observation{o})
	if p := r.Members[o.Member()]; offer != nil || !isRecoveryPhase[SettledPhase](p) || p.Agent != current || p.Try != 0 {
		t.Fatalf("new hire inherited recovery from old hire: offer=%+v, phase=%+v", offer, p)
	}
}

func TestLiveReplacementWithoutReportsStopsAtFive(t *testing.T) {
	record, launch, claim, pane, now := recoveryApprovalFixture(t, Live)
	for i := 1; i <= MaxTries; i++ {
		current, _ := launch.CurrentAgent(claim.Agent())
		approval := approveRecoveryFixture(t, record, launch, claim, pane)
		nextID := staffing.InvocationID("replacement-" + strconv.Itoa(i))
		next, err := approval.Begin(launch, nextID, current.Kind)
		if err != nil {
			t.Fatal(err)
		}
		next.Resume = staffing.ConversationSelection{Ref: "conversation"}
		if err := launch.Place(next, "window", pane.Pane, next.Resume.Ref); err != nil {
			t.Fatal(err)
		}
		ref := staffing.AgentRef{Member: next.Member, ID: next.ID, Pane: pane.Pane}
		result, err := launch.ReplacementClosed(ref, staffing.Closed)
		if err != nil || !record.AcceptReplacement(claim, result) {
			t.Fatalf("did not accept replacement %d: %+v, %v", i, result, err)
		}
		pane.PID++
		observation := []Observation{{Agent: ref, Presence: Live, On: Resting, PID: pane.PID,
			LastInput: pane.LastInput, Started: pane.Started}}
		now = now.Add(ReportGrace)
		if offer := record.Step(record.Generation, record.Instance, now, observation); offer != nil {
			t.Fatal("retry was offered without backoff")
		}
		p := record.Members[claim.Member()]
		if p.Try != i || p.ReportsMissed != i || p.MissedEveryReport() != (i == MaxTries) {
			t.Fatalf("attempt %d report accounting: %+v", i, p)
		}
		if i == MaxTries {
			if !isRecoveryPhase[NeedsPersonPhase](p) || p.Reason() != AttemptsExhausted || len(record.Restarts) != MaxTries {
				t.Fatalf("replacements did not stop: %+v, restarts=%v", p, record.Restarts)
			}
			if offer := record.Step(record.Generation, record.Instance, now.Add(time.Hour), observation); offer != nil {
				t.Fatal("offered a sixth replacement")
			}
			break
		}
		if offer := record.Step(record.Generation, record.Instance, now.Add(time.Second), observation); offer != nil {
			t.Fatal("next resting observation bypassed backoff")
		}
		now = now.Add(time.Minute << (i - 1))
		offer := record.Step(record.Generation, record.Instance, now, observation)
		if !record.MayClaim(offer, pane, now) || !record.Begin(*offer, now) {
			t.Fatalf("try %d did not qualify after backoff: %+v", i+1, offer)
		}
		claim = *offer
	}
}
