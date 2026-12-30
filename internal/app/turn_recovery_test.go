package app

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/staffing"

	harness "github.com/aq2bq/hergy/internal/agentcli"
	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/domain/instructions"
	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"

	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"

	"github.com/aq2bq/hergy/internal/recovery"
	recoveryfile "github.com/aq2bq/hergy/internal/recovery/statefile"
)

type recoveryIO struct {
	readErr, sessionErr, findErr error
	replaceErr                   error
	cleanupErr                   error
	live                         recovery.PaneObservation
	found                        bool
	ref                          staffing.AgentRef
	reads, liveReads, starts     int
	prepared                     staffing.MemberStart
}

func (d *recoveryIO) ReadRecoveryPane(pane name.PaneID) (recovery.PaneObservation, error) {
	d.reads++
	return recovery.PaneObservation{Pane: staffing.PaneRef(pane), Presence: recovery.Exited}, d.readErr
}
func (d *recoveryIO) ReadLiveRecoveryPane(pane name.PaneID, _ staffing.MemberStart, _ string) (recovery.PaneObservation, error) {
	d.liveReads++
	live := d.live
	live.Pane = staffing.PaneRef(pane)
	return live, d.readErr
}
func (d *recoveryIO) RecoverySession(staffing.AgentRef) (staffing.ConversationRef, error) {
	return "saved-session", d.sessionErr
}
func (d *recoveryIO) ReplaceRecoveryPane(_ recovery.PaneObservation, start *staffing.MemberStart, focus bool,
	approval staffing.RecoveryReplacement) (name.PaneID, staffing.ReplacementResult, error) {
	if d.replaceErr != nil {
		return "", staffing.ReplacementResult{}, d.replaceErr
	}
	d.starts++
	d.prepared = *start
	if !focus || start.Resume == nil || start.Resume.SessionValue != "saved-session" {
		return "", staffing.ReplacementResult{}, errors.New("wrong recovery launch")
	}
	ref := d.ref
	launch := staffing.Restore(staffing.Registration{Ref: ref.Member.Launch, Invocations: map[string]staffing.Invocation{
		ref.Member.Name: {ID: ref.ID, Label: ref.Member.Name, Pane: ref.Pane, Kind: start.Kind},
	}})
	old, _ := launch.Agent(ref.Member.Name)
	request, requestErr := launch.RequestReplacement(ref, "")
	if requestErr != nil {
		return "", staffing.ReplacementResult{}, errors.New("wrong recovery agent")
	}
	const id = "new-attempt"
	_, err := approval.Begin(launch, old, request, id, start.Kind)
	if err != nil {
		return "", staffing.ReplacementResult{}, err
	}
	next := staffing.StartRequest{Member: ref.Member, ID: id, Kind: start.Kind}
	if err := launch.Place(next, "window", "replacement", "saved-session"); err != nil {
		return "", staffing.ReplacementResult{}, err
	}
	agent, _ := launch.Agent(ref.Member.Name)
	oldClose := staffing.Closed
	if d.cleanupErr != nil {
		oldClose = staffing.CloseRefused
	}
	result, err := launch.ReplacementClosed(agent.Ref, oldClose)
	return "replacement", result, errors.Join(err, d.cleanupErr)
}
func (d *recoveryIO) Lookup(name.Target) (staffingrex.Agent, error) {
	return staffingrex.Agent{}, nil
}
func (d *recoveryIO) RetainedSession(name.Target) (staffingrex.Agent, error) {
	return staffingrex.Agent{}, nil
}
func (d *recoveryIO) Args(id string) []string { return []string{"--resume", id} }
func (d *recoveryIO) Find(_ context.Context, _ harness.SessionEnvironment, ids []string) (map[string]bool, error) {
	if len(ids) == 0 {
		return nil, d.findErr
	}
	return map[string]bool{ids[0]: d.found}, d.findErr
}

func recoveryFixture(t *testing.T) (*turnRecovery, *recoveryIO, turnObservation, time.Time) {
	t.Helper()
	return recoveryFixtureFor(t, "claude")
}

func recoveryFixtureFor(t *testing.T, kind string) (*turnRecovery, *recoveryIO, turnObservation, time.Time) {
	t.Helper()
	f := newTurnsFixture(t)
	a := f.registerKind(t, kind, true)
	store, err := staffingfile.Open()
	if err != nil {
		t.Fatal(err)
	}
	run, _, err := store.Read(f.w.team)
	if err != nil {
		t.Fatal(err)
	}
	member, err := f.w.team.Member(fixtureMemberName("lead"))
	if err != nil {
		t.Fatal(err)
	}
	agent, _ := run.Staffing().Agent(a.Label)
	driver := &recoveryIO{found: true, ref: agent.Ref}
	r := &turnRecovery{store: store, watch: &recoveryfile.Watch{Path: recoveryfile.Path(t.TempDir(), "demo")}, driver: driver, sessions: driver,
		resolved: &Resolved{Starts: []staffing.MemberStart{{Name: member, Kind: agentkind.FromProfile(kind)}}},

		lookupResume: func(agentkind.Kind) (harness.Resume, bool) { return driver, true }}
	t.Cleanup(r.watch.ReleaseRestart)
	r.watch.Record.Step(run.Staffing().Ref(), "old", f.now, []recovery.Observation{{Agent: agent.Ref, Presence: recovery.Live, Report: recovery.ReadyReport}})
	s := turnObservation{Run: run, Instance: "new", Recovery: []recovery.Observation{{Agent: agent.Ref, Presence: recovery.Exited}}}
	if _, err := r.step(t.Context(), s, f.now, nil); err != nil {
		t.Fatal(err)
	}
	return r, driver, s, f.now.Add(recovery.ShellGrace)
}

func TestRecoveryRestoresTheDeliveredInstructions(t *testing.T) {
	for _, tc := range []struct {
		kind   string
		args   []string
		method instructions.Method
	}{
		{"claude", nil, instructions.File},
		{"codex", nil, instructions.Argument},
		{"agy", nil, instructions.File},
		{"opencode", []string{"--standalone"}, instructions.File},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			t.Setenv("CODEX_HOME", t.TempDir())
			r, d, s, now := recoveryFixtureFor(t, tc.kind)
			r.resolved.Starts[0].Args = tc.args
			r.resolved.Starts[0].Prompt = "Edited template body"
			const saved = "Original instructions with hergy tell @parent and hergy tell @pair"
			s.Run = savedRecoveryBody(t, r, s.Run, tc.method, saved)
			if _, err := r.step(t.Context(), s, now, nil); err != nil {
				t.Fatal(err)
			}
			got := d.prepared.Instructions
			if d.starts != 1 || got == nil || got.Method != tc.method || got.Body != saved {
				t.Fatalf("recovery did not launch with the delivered instructions: starts=%d, instructions=%+v", d.starts, got)
			}
		})
	}
}

func TestRecoveryContinuesWhenSavedInstructionsConflict(t *testing.T) {
	r, d, s, now := recoveryFixture(t)
	r.resolved.Starts[0].Args = []string{"--append-system-prompt=own"}
	s.Run = savedRecoveryBody(t, r, s.Run, instructions.File, "previous rules")
	var log bytes.Buffer
	r.out = &log
	if _, err := r.step(t.Context(), s, now, nil); err != nil {
		t.Fatal(err)
	}
	if d.starts != 1 || d.prepared.Instructions == nil || d.prepared.Instructions.Method != instructions.Message ||
		!strings.Contains(log.String(), "The profile already sets the system instruction argument") {
		t.Fatalf("recovery did not log the conflict and continue: starts=%d, log=%q", d.starts, log.String())
	}
}

func savedRecoveryBody(t *testing.T, r *turnRecovery, run staffingfile.Reading, method instructions.Method, body string) staffingfile.Reading {
	t.Helper()
	agent, ok := run.Staffing().Agent("demo-lead")
	if !ok {
		t.Fatal("no registered lead")
	}
	if err := r.store.RecordPromptResult(run.Name(), staffing.PromptInput{
		Agent: agent.Ref, Short: "lead", Body: "Original template body", SystemBody: body, Delivery: method, Lang: "en",
		Operation: staffing.PromptInitial,
	}, staffing.ReceiptUnconfirmed, time.Unix(10, 0)); err != nil {
		t.Fatal(err)
	}
	saved, ok, err := r.store.Read(run.Name())
	if err != nil || !ok {
		t.Fatalf("read saved receipt: %v", err)
	}
	if len(saved.Members()) != 0 {
		t.Fatal("recovery system text appeared as a confirmed receipt")
	}
	return saved
}

func TestRecoveryPreparationErrorsHaveABoundedRetry(t *testing.T) {
	expected := errors.New("observation failed")
	for _, stage := range []string{"pane", "session", "storage"} {
		t.Run(stage, func(t *testing.T) {
			r, d, s, now := recoveryFixture(t)
			switch stage {
			case "pane":
				d.readErr = expected
			case "session":
				d.sessionErr = expected
			case "storage":
				d.findErr = expected
			}
			for i := 1; i <= recovery.MaxTries; i++ {
				if _, err := r.step(t.Context(), s, now, nil); !errors.Is(err, expected) {
					t.Fatalf("try %d returned %v", i, err)
				}
				if p := r.watch.Record.Members["demo-lead"]; p.Try != i {
					t.Fatalf("try %d not recorded: %+v", i, p)
				}
				if _, err := r.step(t.Context(), s, now.Add(time.Second), nil); err != nil {
					t.Fatalf("no backoff: %v", err)
				}
				now = now.Add(time.Minute << (i - 1))
			}
			if p := r.watch.Record.Members["demo-lead"]; !isRecoveryPhase[recovery.NeedsPersonPhase](p) || p.Reason() != recovery.AttemptsExhausted || d.starts != 0 {
				t.Fatalf("failure did not stop: %+v, launches=%d", p, d.starts)
			}
		})
	}
}

func TestRecoveryMissingConversationNeedsHelpWithoutLaunching(t *testing.T) {
	r, d, s, now := recoveryFixture(t)
	d.found = false
	if _, err := r.step(t.Context(), s, now, nil); err != nil {
		t.Fatal(err)
	}
	var saved recovery.Record
	if err := recoveryfile.Load(r.watch.Path, &saved); err != nil {
		t.Fatal(err)
	}
	if p := saved.Members["demo-lead"]; !isRecoveryPhase[recovery.NeedsPersonPhase](p) || p.Reason() != recovery.MissingConversation || p.StatusConversation("") != "saved-session" || d.starts != 0 {
		t.Fatalf("missing session = %+v, starts=%d", p, d.starts)
	}
}

func TestRecoveryDoesNotReadThePaneWhileAnotherWatcherOwnsTheLock(t *testing.T) {
	r, d, s, now := recoveryFixture(t)
	lock, err := recoveryfile.TryLock(filepath.Dir(r.watch.Path))
	if err != nil || lock == nil {
		t.Fatalf("fixture lock = %v, %v", lock, err)
	}
	defer func() { _ = lock.Close() }()
	if _, err := r.step(t.Context(), s, now, nil); err != nil || d.reads != 0 || d.starts != 0 {
		t.Fatalf("blocked watcher read %d or launched %d, %v", d.reads, d.starts, err)
	}
}

func TestRecoveryReloadDoesNotRepeatAClaimedReplacement(t *testing.T) {
	r, d, s, now := recoveryFixture(t)
	if _, err := r.step(t.Context(), s, now, nil); err != nil || d.starts != 1 {
		t.Fatalf("first replacement = %v, starts=%d", err, d.starts)
	}
	r.watch.ReleaseRestart()
	r.watch.Record = recovery.Record{}
	if err := recoveryfile.Load(r.watch.Path, &r.watch.Record); err != nil {
		t.Fatal(err)
	}
	if p := r.watch.Record.Members["demo-lead"]; !isRecoveryPhase[recovery.RestartingPhase](p) || p.StatusConversation("") != "saved-session" {
		t.Fatalf("lost claim across watcher restart: %+v", p)
	}
	if _, err := r.step(t.Context(), s, now.Add(time.Second), nil); err != nil || d.starts != 1 {
		t.Fatalf("resumed watcher duplicated a start: %v, starts=%d", err, d.starts)
	}
	s.Recovery[0].Agent.ID = "new-attempt"
	s.Recovery[0].Agent.Pane = "replacement"
	s.Recovery[0].Report = recovery.ReadyReport
	if _, err := r.step(t.Context(), s, now.Add(2*time.Second), nil); err != nil ||
		!isRecoveryPhase[recovery.SettledPhase](r.watch.Record.Members["demo-lead"]) || d.starts != 1 {
		t.Fatalf("existing start did not settle: %v, starts=%d", err, d.starts)
	}
}

func TestRecoveryWaitsForTheNewAgentWhenStaffingRecordsCleanupPending(t *testing.T) {
	r, d, snapshot, now := recoveryFixture(t)
	d.cleanupErr = errors.New("both pane closes failed")
	if _, err := r.step(t.Context(), snapshot, now, nil); !errors.Is(err, d.cleanupErr) {
		t.Fatalf("replacement error = %v", err)
	}
	var saved recovery.Record
	if err := recoveryfile.Load(r.watch.Path, &saved); err != nil {
		t.Fatal(err)
	}
	o := &snapshot.Recovery[0]
	p := saved.Members[o.Member()]
	if !isRecoveryPhase[recovery.RestartingPhase](p) || p.State.(recovery.RestartingPhase).AwaitingReport.ID != "new-attempt" || d.starts != 1 {
		t.Fatalf("recovery lost the placed invocation: %+v, starts=%d", p, d.starts)
	}
	o.Agent.ID, o.Agent.Pane, o.Presence, o.Report = "new-attempt", "replacement", recovery.Live, recovery.ReadyReport
	if _, err := r.step(t.Context(), snapshot, now.Add(time.Second), nil); err != nil {
		t.Fatal(err)
	}
	if p = r.watch.Record.Members[o.Member()]; !isRecoveryPhase[recovery.SettledPhase](p) || p.State.(recovery.SettledPhase).Outcome != recovery.Recovered || d.starts != 1 {
		t.Fatalf("ready invocation did not settle recovery: %+v, starts=%d", p, d.starts)
	}
}

func TestRecoveryReloadAfterClaimBeforeStartWaitsForTheDeadline(t *testing.T) {
	r, d, s, now := recoveryFixture(t)
	req := r.watch.Record.Step(s.Run.Staffing().Ref(), s.Instance, now, s.Recovery)
	if req == nil || !r.watch.Record.Begin(*req, now) {
		t.Fatal("could not reproduce saved claim")
	}
	if err := r.save(s.Run); err != nil {
		t.Fatal(err)
	}
	r.watch.Record = recovery.Record{}
	if err := recoveryfile.Load(r.watch.Path, &r.watch.Record); err != nil {
		t.Fatal(err)
	}
	for _, at := range []time.Time{
		now.Add(time.Second), now.Add(recovery.ReportGrace),
		now.Add(recovery.ReportGrace + time.Minute - time.Second),
	} {
		if _, err := r.step(t.Context(), s, at, nil); err != nil || d.reads != 0 || d.starts != 0 {
			t.Fatalf("premature retry at %v: %v, reads=%d starts=%d", at, err, d.reads, d.starts)
		}
	}
	if _, err := r.step(t.Context(), s, now.Add(recovery.ReportGrace+time.Minute), nil); err != nil || d.starts != 1 {
		t.Fatalf("retry after the deadline: %v, starts=%d", err, d.starts)
	}
}

func liveRecoveryFixture(t *testing.T) (*turnRecovery, *recoveryIO, turnObservation, time.Time) {
	t.Helper()
	r, d, snapshot, now := recoveryFixture(t)
	snapshot.Recovery[0].Presence = recovery.Live
	d.live = recovery.PaneObservation{Presence: recovery.Live, PID: 42, State: recovery.Resting,
		LastInput: now.Add(-recovery.QuietTerminal)}
	return r, d, snapshot, now
}

func TestLiveRecoveryDoesNotReplaceAnActivePane(t *testing.T) {
	for _, reason := range []recovery.Reason{recovery.UnsentText, recovery.BackgroundTask, recovery.TurnRunning, recovery.RecentInput} {
		t.Run(string(reason), func(t *testing.T) {
			r, d, s, now := liveRecoveryFixture(t)
			if reason == recovery.RecentInput {
				d.live.LastInput = now
			} else {
				d.live.State = reason
			}
			for _, offset := range []time.Duration{0, recovery.ReportGrace} {
				if _, err := r.step(t.Context(), s, now.Add(offset), nil); err != nil {
					t.Fatal(err)
				}
			}
			p := r.watch.Record.Members[s.Recovery[0].Member()]
			if d.liveReads != 2 || d.reads != 0 || d.starts != 0 || !isRecoveryPhase[recovery.WaitingPhase](p) || p.Reason() != reason {
				t.Fatalf("phase=%+v, live reads=%d, shell reads=%d, replacements=%d", p, d.liveReads, d.reads, d.starts)
			}
		})
	}
}

func TestLiveRecoveryObservesAgainAfterReadErrors(t *testing.T) {
	r, d, s, now := liveRecoveryFixture(t)
	d.readErr = errors.New("Rex capture failed")
	var next time.Time
	for _, offset := range []time.Duration{0, recovery.ReportGrace} {
		var err error
		next, err = r.step(t.Context(), s, now.Add(offset), nil)
		if err != nil {
			t.Fatal(err)
		}
	}
	member := s.Recovery[0].Member()
	if p := r.watch.Record.Members[member]; !isRecoveryPhase[recovery.NeedsPersonPhase](p) || p.Reason() != recovery.NoObservation ||
		d.starts != 0 || next.IsZero() {
		t.Fatalf("read failure: phase=%+v, next=%v, starts=%d", p, next, d.starts)
	}
	d.readErr = nil
	d.live.State = recovery.UnsentText
	if _, err := r.step(t.Context(), s, next, nil); err != nil {
		t.Fatal(err)
	}
	if p := r.watch.Record.Members[member]; !isRecoveryPhase[recovery.WaitingPhase](p) || p.Reason() != recovery.UnsentText || d.starts != 0 {
		t.Fatalf("did not resume observation: phase=%+v, starts=%d", p, d.starts)
	}
}

func TestLiveRecoveryCancelsWithoutCountingWhenFinalCheckChanges(t *testing.T) {
	r, d, s, now := liveRecoveryFixture(t)
	d.replaceErr = recovery.ErrPaneChanged
	for _, offset := range []time.Duration{0, recovery.RestingGrace} {
		if _, err := r.step(t.Context(), s, now.Add(offset), nil); err != nil {
			t.Fatal(err)
		}
	}
	p := r.watch.Record.Members[s.Recovery[0].Member()]
	if !isRecoveryPhase[recovery.WaitingPhase](p) || p.Reason() != recovery.RecentInput || p.State.(recovery.WaitingPhase).Rest != nil ||
		p.Try != 0 || d.starts != 0 || len(r.watch.Record.Restarts) != 0 {
		t.Fatalf("cancelled replacement: phase=%+v, restarts=%+v, starts=%d", p, r.watch.Record.Restarts, d.starts)
	}
	lock, err := recoveryfile.TryLock(filepath.Dir(r.watch.Path))
	if err != nil || lock == nil {
		t.Fatalf("the cancelled replacement retained the restart lock: %v", err)
	}
	if err := lock.Close(); err != nil {
		t.Fatal(err)
	}

	d.replaceErr = nil
	for _, offset := range []time.Duration{time.Second, time.Second + recovery.RestingGrace} {
		if _, err := r.step(t.Context(), s, now.Add(recovery.RestingGrace+offset), nil); err != nil {
			t.Fatal(err)
		}
	}
	if p := r.watch.Record.Members[s.Recovery[0].Member()]; !isRecoveryPhase[recovery.RestartingPhase](p) || p.Try != 1 || d.starts != 1 {
		t.Fatalf("next replacement: phase=%+v, starts=%d", p, d.starts)
	}
}

func TestLiveRecoveryStopsAfterFiveReplacementsWithoutReports(t *testing.T) {
	r, d, s, now := liveRecoveryFixture(t)
	var log strings.Builder
	r.out = &log
	step := func(at time.Time) {
		t.Helper()
		if _, err := r.step(t.Context(), s, at, nil); err != nil {
			t.Fatal(err)
		}
	}
	member := s.Recovery[0].Member()
	step(now)
	now = now.Add(recovery.RestingGrace)
	for i := 1; i <= recovery.MaxTries; i++ {
		step(now)
		if p := r.watch.Record.Members[member]; !isRecoveryPhase[recovery.RestartingPhase](p) || p.Try != i ||
			d.starts != i || len(r.watch.Record.Restarts) != i {
			t.Fatalf("try %d: phase=%+v, starts=%d, restarts=%+v", i, p, d.starts, r.watch.Record.Restarts)
		}
		now = now.Add(recovery.ReportGrace)
		step(now)
		if i < recovery.MaxTries {
			step(now.Add(time.Second))
			if d.starts != i {
				t.Fatalf("retried without backoff after try %d", i)
			}
			now = now.Add(time.Minute << (i - 1))
		}
	}
	step(now.Add(time.Hour))
	if p := r.watch.Record.Members[member]; !isRecoveryPhase[recovery.NeedsPersonPhase](p) || p.Reason() != recovery.AttemptsExhausted ||
		d.starts != recovery.MaxTries || !strings.Contains(log.String(), i18n.T("status.recovery_exhausted")) {
		t.Fatalf("last try: phase=%+v, starts=%d, log=%q", p, d.starts, &log)
	}
}

type refusedDelivery struct{ err error }

func (p refusedDelivery) PromptWait(name.Target, i18n.AgentText, int) error { return p.err }
func (p refusedDelivery) ConfirmPrompt(name.Target, i18n.AgentText) error   { return p.err }

func TestGoneDeliveryIsOnlyRequeuedDuringRecovery(t *testing.T) {
	for _, repairing := range []bool{false, true} {
		f := newTurnsFixture(t)
		f.register(t)
		f.w.terminal = refusedDelivery{&staffingrex.Failure{Kind: staffingrex.Gone, Cause: errors.New("departed service")}}
		if repairing {
			f.w.recovery = &turnRecovery{watch: &recoveryfile.Watch{Record: recovery.Record{Generation: f.w.generation, Instance: "instance",
				Members: map[string]recovery.Phase{"demo-lead": {State: recovery.CheckingPhase{}}}}}}
		}
		run := teamState(t, "demo")
		f.set("demo-lead", "idle", 1)
		if _, err := f.w.prepareTurnModel(run.Staffing(), f.now); err != nil {
			t.Fatal(err)
		}
		member := f.w.watch.Instance().NamedMember("lead")
		f.w.watch.Instance().RecordLegacyTell("human", "lead", "body", f.now, recovery.RestoreHeldTell(member.Agent().Ref()))
		batch := readBoxDelivery(t, f.w.watch.Instance(), member.Agent().Ref(), f.now)
		f.w.effects(nil).Deliver(batch, "")
		if repairing {
			if len(member.Box()) != 1 {
				t.Fatal("lost message while member was recovering")
			}
		} else if f.w.display().Holder != "human" || len(member.Box()) != 0 || !strings.Contains(f.out.String(), "departed service") {
			t.Fatalf("normal absence disappeared silently: %+v, %q", f.w.display(), f.out)
		}
	}
}

func isRecoveryPhase[T recovery.PhaseState](phase recovery.Phase) bool {
	_, ok := phase.State.(T)
	return ok
}
