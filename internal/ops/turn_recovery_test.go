package ops

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/definition"
	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/ops/internal/harness"
	"github.com/aq2bq/hergy/internal/ops/internal/host"
	"github.com/aq2bq/hergy/internal/ops/internal/recovery"
	"github.com/aq2bq/hergy/internal/ops/internal/runningstate"
	"github.com/aq2bq/hergy/internal/ops/internal/terminal"
	"github.com/aq2bq/hergy/internal/ops/internal/turns"
)

type recoveryIO struct {
	readErr, sessionErr, findErr error
	found                        bool
	reads, starts                int
}

func (d *recoveryIO) ReadRecoveryPane(name.PaneID) (host.RecoveryPane, error) {
	d.reads++
	return host.RecoveryPane{Presence: recovery.Exited}, d.readErr
}
func (d *recoveryIO) ReadLiveRecoveryPane(name.PaneID, definition.Start, string) (host.RecoveryPane, error) {
	return host.RecoveryPane{}, d.readErr
}
func (d *recoveryIO) RecoverySession(runningstate.RexAttempt) (string, error) {
	return "saved-session", d.sessionErr
}
func (d *recoveryIO) ReplaceRecoveryPane(_ host.RecoveryPane, start *definition.Start, focus bool) (name.PaneID, error) {
	d.starts++
	if !focus || start.Resume == nil || start.Resume.SessionValue != "saved-session" {
		return "", errors.New("wrong recovery launch")
	}
	return "replacement", nil
}
func (d *recoveryIO) Lookup(name.Target) (terminal.Agent, error) {
	return terminal.Agent{}, nil
}
func (d *recoveryIO) RetainedSession(name.Target) (terminal.Agent, error) {
	return terminal.Agent{}, nil
}
func (d *recoveryIO) Args(id string) []string { return []string{"--resume", id} }
func (d *recoveryIO) Find(_ context.Context, _ definition.Start, ids []string) (map[string]bool, error) {
	if len(ids) == 0 {
		return nil, d.findErr
	}
	return map[string]bool{ids[0]: d.found}, d.findErr
}

func recoveryFixture(t *testing.T) (*turnRecovery, *recoveryIO, host.RexTurnSnapshot, time.Time) {
	t.Helper()
	f := newTurnsFixture(t)
	a := f.registerKind(t, "claude")
	store, err := runningstate.Open()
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
	driver := &recoveryIO{found: true}
	r := &turnRecovery{store: store, path: recovery.Path(t.TempDir(), "demo"), driver: driver,
		resolved:     &Resolved{Starts: []definition.Start{{Name: member, Kind: "claude"}}},
		checks:       map[string]recoveryCheck{},
		lookupResume: func(string) (harness.Resume, bool) { return driver, true }}
	t.Cleanup(r.unlock)
	r.record.Step(run.Generation().String(), "old", f.now, []recovery.Observation{{Member: a.Label, Attempt: a.ID, Presence: recovery.Live, Status: "idle"}})
	s := host.RexTurnSnapshot{Run: run, Instance: "new", Recovery: []recovery.Observation{{Member: a.Label, Attempt: a.ID, Presence: recovery.Exited}}}
	if err := r.step(t.Context(), s, f.now, nil); err != nil {
		t.Fatal(err)
	}
	return r, driver, s, f.now.Add(recovery.ShellGrace)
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
				if err := r.step(t.Context(), s, now, nil); !errors.Is(err, expected) {
					t.Fatalf("try %d returned %v", i, err)
				}
				if p := r.record.Members["demo-lead"]; p.Try != i {
					t.Fatalf("try %d not recorded: %+v", i, p)
				}
				if err := r.step(t.Context(), s, now.Add(time.Second), nil); err != nil {
					t.Fatalf("no backoff: %v", err)
				}
				now = now.Add(time.Minute << (i - 1))
			}
			if p := r.record.Members["demo-lead"]; p.Kind != recovery.NeedsPerson || p.On != recovery.AttemptsExhausted || d.starts != 0 {
				t.Fatalf("failure did not stop: %+v, launches=%d", p, d.starts)
			}
		})
	}
}

func TestRecoveryMissingSessionNeedsHelpWithoutLaunching(t *testing.T) {
	r, d, s, now := recoveryFixture(t)
	d.found = false
	if err := r.step(t.Context(), s, now, nil); err != nil {
		t.Fatal(err)
	}
	var saved recovery.Record
	if err := recovery.Load(r.path, &saved); err != nil {
		t.Fatal(err)
	}
	if p := saved.Members["demo-lead"]; p.Kind != recovery.NeedsPerson || p.On != recovery.MissingSession || p.Session != "saved-session" || d.starts != 0 {
		t.Fatalf("missing session = %+v, starts=%d", p, d.starts)
	}
}

func TestRecoveryDoesNotReadThePaneWhileAnotherWatcherOwnsTheLock(t *testing.T) {
	r, d, s, now := recoveryFixture(t)
	lock, err := recovery.TryLock(filepath.Dir(r.path))
	if err != nil || lock == nil {
		t.Fatalf("fixture lock = %v, %v", lock, err)
	}
	defer func() { _ = lock.Close() }()
	if err := r.step(t.Context(), s, now, nil); err != nil || d.reads != 0 || d.starts != 0 {
		t.Fatalf("blocked watcher read %d or launched %d, %v", d.reads, d.starts, err)
	}
}

func TestRecoveryReloadDoesNotRepeatAClaimedReplacement(t *testing.T) {
	r, d, s, now := recoveryFixture(t)
	if err := r.step(t.Context(), s, now, nil); err != nil || d.starts != 1 {
		t.Fatalf("first replacement = %v, starts=%d", err, d.starts)
	}
	r.unlock()
	r.record = recovery.Record{}
	if err := recovery.Load(r.path, &r.record); err != nil {
		t.Fatal(err)
	}
	if p := r.record.Members["demo-lead"]; p.Kind != recovery.Restarting || p.Session != "saved-session" {
		t.Fatalf("lost claim across watcher restart: %+v", p)
	}
	if err := r.step(t.Context(), s, now.Add(time.Second), nil); err != nil || d.starts != 1 {
		t.Fatalf("resumed watcher duplicated a start: %v, starts=%d", err, d.starts)
	}
	s.Recovery[0].Attempt = "new-attempt"
	s.Recovery[0].Status = "idle"
	if err := r.step(t.Context(), s, now.Add(2*time.Second), nil); err != nil ||
		r.record.Members["demo-lead"].Kind != recovery.Settled || d.starts != 1 {
		t.Fatalf("existing start did not settle: %v, starts=%d", err, d.starts)
	}
}

func TestRecoveryReloadAfterClaimBeforeStartWaitsForTheDeadline(t *testing.T) {
	r, d, s, now := recoveryFixture(t)
	req := r.record.Step(s.Run.Generation().String(), s.Instance, now, s.Recovery)
	if req == nil || !r.record.Begin(*req, now) {
		t.Fatal("could not reproduce saved claim")
	}
	if err := r.save(s.Run); err != nil {
		t.Fatal(err)
	}
	r.record = recovery.Record{}
	if err := recovery.Load(r.path, &r.record); err != nil {
		t.Fatal(err)
	}
	for _, at := range []time.Time{
		now.Add(time.Second), now.Add(recovery.ReportGrace),
		now.Add(recovery.ReportGrace + time.Minute - time.Second),
	} {
		if err := r.step(t.Context(), s, at, nil); err != nil || d.reads != 0 || d.starts != 0 {
			t.Fatalf("premature retry at %v: %v, reads=%d starts=%d", at, err, d.reads, d.starts)
		}
	}
	if err := r.step(t.Context(), s, now.Add(recovery.ReportGrace+time.Minute), nil); err != nil || d.starts != 1 {
		t.Fatalf("retry after the deadline: %v, starts=%d", err, d.starts)
	}
}

type refusedDelivery struct{ err error }

func (p refusedDelivery) PromptWait(name.Target, i18n.AgentText, int) error { return p.err }
func (p refusedDelivery) ConfirmPrompt(name.Target, i18n.AgentText) error   { return p.err }

func TestGoneDeliveryIsOnlyRequeuedDuringRecovery(t *testing.T) {
	for _, repairing := range []bool{false, true} {
		f := newTurnsFixture(t)
		f.register(t)
		f.w.terminal = refusedDelivery{&terminal.Failure{Kind: terminal.Gone, Cause: errors.New("departed service")}}
		if repairing {
			f.w.recovery = &turnRecovery{record: recovery.Record{Generation: f.w.generation.String(), Instance: "instance",
				Members: map[string]recovery.Phase{"demo-lead": {Kind: recovery.Checking}}}}
		}
		f.w.state.Holder = "lead"
		f.w.state.Pending = map[string][]turns.Message{"lead": {{From: turns.Human, Text: "body"}}}
		actions := turns.Step(f.w.state, turns.Input{At: f.now, Now: []turns.Agent{{Name: "lead", Status: "idle"}}})
		f.w.deliver(actions[0], "")
		if repairing {
			if len(f.w.state.Pending["lead"]) != 1 {
				t.Fatal("lost message while member was recovering")
			}
		} else if f.w.state.Holder != turns.Human || len(f.w.state.Pending["lead"]) != 0 || !strings.Contains(f.out.String(), "departed service") {
			t.Fatalf("normal absence disappeared silently: %+v, %q", f.w.state, f.out)
		}
	}
}
