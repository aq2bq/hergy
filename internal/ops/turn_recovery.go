package ops

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"time"

	"github.com/aq2bq/hergy/internal/definition"
	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/ops/internal/harness"
	"github.com/aq2bq/hergy/internal/ops/internal/host"
	observedname "github.com/aq2bq/hergy/internal/ops/internal/name"
	"github.com/aq2bq/hergy/internal/ops/internal/recovery"
	"github.com/aq2bq/hergy/internal/ops/internal/runningstate"
	"github.com/aq2bq/hergy/internal/ops/internal/sessionlog"
	"github.com/aq2bq/hergy/internal/ops/internal/spawn"
	"github.com/aq2bq/hergy/internal/ops/internal/terminal"
)

type recoveryCheck struct {
	pane  host.RecoveryPane
	since time.Time
}

type recoveryDriver interface {
	terminal.Sessions
	ReadRecoveryPane(name.PaneID) (host.RecoveryPane, error)
	ReadLiveRecoveryPane(name.PaneID, definition.Start, string) (host.RecoveryPane, error)
	RecoverySession(runningstate.RexAttempt) (string, error)
	ReplaceRecoveryPane(host.RecoveryPane, *definition.Start, bool) (name.PaneID, error)
}

type turnRecovery struct {
	resolved     *Resolved
	out          io.Writer
	driver       recoveryDriver
	lookupResume func(string) (harness.Resume, bool)
	store        runningstate.Store
	path         string
	record       recovery.Record
	lock         *os.File
	checks       map[string]recoveryCheck
	next         time.Time
}

func (r *turnRecovery) unlock() {
	if r.lock != nil {
		_ = r.lock.Close()
		r.lock = nil
	}
}

func (r *turnRecovery) save(run runningstate.State) error {
	return r.store.WithGeneration(run.Name(), run.Generation(), func(runningstate.State) error {
		return recovery.Save(r.path, r.record)
	})
}

func (r *turnRecovery) step(ctx context.Context, s host.RexTurnSnapshot, now time.Time, recorder *sessionlog.Recorder) error {
	if s.Instance == "" {
		return nil
	}
	before := r.record
	before.Members = maps.Clone(before.Members)
	defer r.logChanges(before, now)
	if before.Instance != s.Instance {
		clear(r.checks)
	}
	s.Recovery = slices.Clone(s.Recovery)
	live := r.observeLive(s)
	req := r.record.Step(s.Run.Generation().String(), s.Instance, now, s.Recovery)
	if !r.record.RestartInProgress() {
		r.unlock()
	}
	defer func() { r.next = recoveryDeadline(r.record, s.Recovery, now) }()
	if !reflect.DeepEqual(before, r.record) {
		if err := r.save(s.Run); err != nil {
			return err
		}
	}
	if req == nil {
		return nil
	}
	return r.restart(ctx, s, req, now, recorder, live)
}

func recoveryDeadline(record recovery.Record, observed []recovery.Observation, now time.Time) time.Time {
	var next time.Time
	for _, o := range observed {
		p := record.Members[o.Member]
		var deadline time.Time
		switch p.Kind {
		case recovery.Ended:
		case recovery.Settled:
			if !p.Since.IsZero() {
				deadline = p.Since.Add(recovery.EndGrace)
			}
		case recovery.Checking:
			grace := recovery.ReportGrace
			if o.Presence == recovery.Shell || o.Presence == recovery.Exited {
				grace = recovery.ShellGrace
			}
			deadline = p.Since.Add(grace)
			if o.Presence == recovery.Live && o.Status == "" {
				deadline = earlierDeadline(deadline, now.Add(time.Second))
			}
		case recovery.Waiting, recovery.NeedsPerson:
			if o.Presence == recovery.Live && o.Status == "" && o.On != recovery.NoClassifier && p.ObservesLive() {
				deadline = now.Add(time.Second)
			}
		case recovery.Restarting:
			deadline = p.Since.Add(recovery.ReportGrace)
		}
		if !deadline.IsZero() {
			if !now.Before(deadline) {
				deadline = now.Add(time.Second)
			}
			next = earlierDeadline(next, deadline)
		}
	}
	return next
}

func earlierDeadline(a, b time.Time) time.Time {
	if a.IsZero() || !b.IsZero() && b.Before(a) {
		return b
	}
	return a
}

func (r *turnRecovery) observeLive(s host.RexTurnSnapshot) map[string]host.RecoveryPane {
	if r.record.Instance == "" || r.record.Generation != s.Run.Generation().String() {
		return nil
	}
	var seen map[string]host.RecoveryPane
	for i := range s.Recovery {
		o := &s.Recovery[i]
		if o.Presence != recovery.Live || o.Status != "" {
			continue
		}
		phase := r.record.Members[o.Member]
		if r.record.Instance == s.Instance && !phase.ObservesLive() {
			continue
		}
		a, found := s.Run.RexAttempt(o.Member)
		if !found || !harness.Lookup(a.Kind).LiveRecovery().Supported() {
			continue
		}
		o.On = recovery.NoObservation
		start, found := r.startFor(s.Run, o.Member)
		if !found || start.Kind != a.Kind {
			continue
		}
		session, err := r.driver.RecoverySession(a)
		if err != nil || session == "" {
			continue
		}
		pane, err := r.driver.ReadLiveRecoveryPane(name.PaneID(a.BlockID), start, session)
		o.PID = pane.PID
		if err != nil {
			continue
		}
		o.On, o.LastInput = pane.State, pane.LastInput
		if o.On == recovery.Resting {
			if seen == nil {
				seen = make(map[string]host.RecoveryPane)
			}
			seen[o.Member] = pane
		}
	}
	return seen
}

func (r *turnRecovery) restart(ctx context.Context, s host.RexTurnSnapshot, req *recovery.Request, now time.Time, recorder *sessionlog.Recorder, live map[string]host.RecoveryPane) error {
	lock, err := recovery.TryLock(filepath.Dir(r.path))
	if err != nil || lock == nil {
		return err
	}
	r.lock = lock
	defer func() {
		if !r.record.RestartInProgress() {
			r.unlock()
		}
	}()
	observations := slices.Clone(s.Recovery)
	for req != nil {
		a, ok := s.Run.RexAttempt(req.Member)
		if !ok || a.ID != req.Attempt {
			return nil
		}
		observed, ready := live[req.Member]
		if ready {
			return r.startLocked(ctx, s.Run, *req, a, observed, now, recorder)
		}
		observed, err = r.driver.ReadRecoveryPane(name.PaneID(a.BlockID))
		if err != nil {
			if r.record.Begin(*req, now) {
				return r.preparationFailed(s.Run, req.Member, now, err)
			}
			return err
		}
		if r.canReplace(req.Member, observed, now) {
			return r.startLocked(ctx, s.Run, *req, a, observed, now, recorder)
		}
		for i := range observations {
			if observations[i].Member == req.Member {
				observations[i].Busy = true
				break
			}
		}
		req = r.record.Step(s.Run.Generation().String(), s.Instance, now, observations)
	}
	return nil
}

func (r *turnRecovery) preparationFailed(run runningstate.State, member string, now time.Time, err error) error {
	r.record.Retry(member, now)
	return errors.Join(err, r.save(run))
}

func (r *turnRecovery) canReplace(member string, observed host.RecoveryPane, now time.Time) bool {
	if observed.Presence == recovery.Exited {
		return true
	}
	if observed.Presence != recovery.Shell {
		delete(r.checks, member)
		return false
	}
	last := r.checks[member]
	if observed != last.pane {
		r.checks[member] = recoveryCheck{pane: observed, since: now}
		return false
	}
	return observed.QuietSince(last.pane, last.since, now)
}

func (r *turnRecovery) startLocked(ctx context.Context, run runningstate.State, req recovery.Request, a runningstate.RexAttempt, observed host.RecoveryPane, now time.Time, recorder *sessionlog.Recorder) error {
	start, ok := r.startFor(run, a.Label)
	if !ok || start.Kind != a.Kind {
		r.record.NeedsHelp(req, recovery.NoSession, "", nil)
		return r.save(run)
	}
	if !r.record.Begin(req, now) {
		return nil
	}
	if err := r.save(run); err != nil {
		return r.preparationFailed(run, req.Member, now, err)
	}
	id, err := r.driver.RecoverySession(a)
	if err != nil {
		return r.preparationFailed(run, req.Member, now, err)
	}
	resume, ok := r.lookupResume(start.Kind)
	if !ok || id == "" {
		r.record.NeedsHelp(req, recovery.NoSession, id, nil)
		return r.save(run)
	}
	found, err := resume.Find(ctx, start, []string{id})
	if err != nil {
		return r.preparationFailed(run, req.Member, now, err)
	}
	if !found[id] {
		r.record.NeedsHelp(req, recovery.MissingSession, id, r.alternatives(ctx, run, start, resume, id))
		return r.save(run)
	}
	start.Resume = &definition.Resume{Args: resume.Args(id), SessionKind: "id", SessionValue: id}
	r.record.RecordRestart(req.Member, id)
	if err := r.save(run); err != nil {
		return r.preparationFailed(run, req.Member, now, err)
	}
	pane, err := r.driver.ReplaceRecoveryPane(observed, &start, true)
	if errors.Is(err, host.ErrRecoveryChanged) && observed.Presence == recovery.Live {
		r.record.CancelRestart(req)
		return r.save(run)
	}
	if err != nil {
		return r.preparationFailed(run, req.Member, now, err)
	}
	if r.out != nil {
		fmt.Fprint(r.out, i18n.Tf("turns.recovery_restarted", req.Member, id, r.record.Members[req.Member].Try, recovery.MaxTries))
	}
	delete(r.checks, req.Member)
	if recorder != nil {
		recorder.Start(r.driver, &start, pane, now, "")
	}
	return nil
}

func (r *turnRecovery) startFor(run runningstate.State, member string) (definition.Start, bool) {
	for _, start := range r.resolved.Starts {
		if start.Name.String() == member {
			return start, true
		}
	}
	for _, worker := range run.Workers() {
		if worker.Name == member {
			short := name.ShortIn(observedname.Observe(member), run.Name().Observation()).String()
			start, err := spawn.Plan(run.Name(), r.resolved.Starts, r.resolved.Profiles, short, worker.Purpose, "", worker.From)
			if err != nil {
				return definition.Start{}, false
			}
			wireStart(start, run.Name().String())
			return *start, true
		}
	}
	return definition.Start{}, false
}

func (r *turnRecovery) alternatives(ctx context.Context, run runningstate.State, start definition.Start, resume harness.Resume, id string) []string {
	log, err := openSessionLog()
	if err != nil {
		return nil
	}
	history, err := log.ResumeSessions(run.Name(), r.resolved.Project)
	if err != nil {
		return nil
	}
	var ids []string
	for _, choice := range history.Previous[start.Name.String()] {
		if choice.Agent == start.Kind && choice.Value != id {
			ids = append(ids, choice.Value)
		}
	}
	found, err := resume.Find(ctx, start, ids)
	if err != nil {
		return nil
	}
	var result []string
	for _, option := range ids {
		if found[option] {
			result = append(result, option)
		}
	}
	return result
}
