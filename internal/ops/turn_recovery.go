package ops

import (
	"context"
	"errors"
	"fmt"
	"io"
	"reflect"
	"slices"
	"time"

	"github.com/aq2bq/hergy/internal/staffing"

	harness "github.com/aq2bq/hergy/internal/agentcli"
	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/ops/internal/host"
	observedname "github.com/aq2bq/hergy/internal/ops/internal/name"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"

	"github.com/aq2bq/hergy/internal/ops/internal/spawn"
	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"

	"github.com/aq2bq/hergy/internal/recovery"
	recoveryfile "github.com/aq2bq/hergy/internal/recovery/statefile"
	"github.com/aq2bq/hergy/internal/staffing/statefile/sessionlog"
)

type recoveryDriver interface {
	staffingrex.Sessions
	ReadRecoveryPane(name.PaneID) (recovery.PaneObservation, error)
	ReadLiveRecoveryPane(name.PaneID, staffing.MemberStart, string) (recovery.PaneObservation, error)
	RecoverySession(staffing.AgentRef) (staffing.ConversationRef, error)
	ReplaceRecoveryPane(recovery.PaneObservation, *staffing.MemberStart, bool,
		func(staffing.Agent, staffing.ReplacementRequest) recovery.ReplacementApproval) (name.PaneID, staffing.ReplacementResult, error)
}

type turnRecovery struct {
	resolved     *Resolved
	out          io.Writer
	driver       recoveryDriver
	lookupResume func(agentkind.Kind) (harness.Resume, bool)
	store        staffingfile.Store
	watch        *recoveryfile.Watch
}

func (r *turnRecovery) save(run staffingfile.Reading) error {
	return r.saveGeneration(run.Name(), run.Generation())
}

func (r *turnRecovery) interrupted(team name.TeamName, generation staffing.LaunchRef) error {
	if r.watch.Record.Generation != generation || !r.watch.Record.ObservationInterrupted() {
		return nil
	}
	return r.saveGeneration(team, generation)
}

func (r *turnRecovery) saveGeneration(team name.TeamName, generation staffing.LaunchRef) error {
	return r.store.WithGeneration(team, generation, func(staffingfile.Reading) error {
		return r.watch.Save()
	})
}

func (r *turnRecovery) step(ctx context.Context, s host.RexTurnSnapshot, now time.Time, recorder *sessionlog.Recorder) (deadline time.Time, err error) {
	if s.Instance == "" {
		return deadline, nil
	}
	before := r.watch.Record.Snapshot()
	defer r.logChanges(before, now)
	s.Recovery = slices.Clone(s.Recovery)
	live := r.observeLive(s)
	req := r.watch.Record.Step(s.Run.Staffing().Ref(), s.Instance, now, s.Recovery)
	if !r.watch.Record.RestartInProgress() {
		r.watch.ReleaseRestart()
	}
	defer func() { deadline = r.watch.Record.NextReview(s.Recovery, now) }()
	if !reflect.DeepEqual(before, r.watch.Record.Snapshot()) {
		if err := r.save(s.Run); err != nil {
			return deadline, err
		}
	}
	if req == nil {
		return deadline, nil
	}
	return deadline, r.restart(ctx, s, req, now, recorder, live)
}

func (r *turnRecovery) observeLive(s host.RexTurnSnapshot) map[string]recovery.PaneObservation {
	launch := s.Run.Staffing()
	var seen map[string]recovery.PaneObservation
	for i := range s.Recovery {
		o := &s.Recovery[i]
		if !r.watch.Record.NeedsLivePane(launch.Ref(), s.Instance, *o) {
			continue
		}
		a, found := launch.Agent(o.Member())
		if !found || !harness.Lookup(a.Kind).LiveRecovery().Supported() {
			continue
		}
		o.On = recovery.NoObservation
		start, found := r.startFor(s.Run.Name(), launch, o.Member())
		if !found || start.Kind != a.Kind {
			continue
		}
		session, err := r.driver.RecoverySession(a.Ref)
		if err != nil || session == "" {
			continue
		}
		pane, err := r.driver.ReadLiveRecoveryPane(name.PaneID(a.Ref.Pane), start, string(session))
		o.PID = pane.PID
		if err != nil {
			continue
		}
		o.On, o.LastInput, o.Started = pane.State, pane.LastInput, pane.Started
		if o.On == recovery.Resting {
			if seen == nil {
				seen = make(map[string]recovery.PaneObservation)
			}
			seen[o.Member()] = pane
		}
	}
	return seen
}

func (r *turnRecovery) restart(ctx context.Context, s host.RexTurnSnapshot, req *recovery.Request, now time.Time, recorder *sessionlog.Recorder, live map[string]recovery.PaneObservation) error {
	locked, err := r.watch.TryRestart()
	if err != nil || !locked {
		return err
	}
	defer func() {
		if !r.watch.Record.RestartInProgress() {
			r.watch.ReleaseRestart()
		}
	}()
	observations := slices.Clone(s.Recovery)
	for req != nil {
		a, ok := s.Run.Staffing().Agent(req.Member())
		if !ok || a.Ref != req.Agent() {
			return nil
		}
		observed, ready := live[req.Member()]
		if !ready {
			observed, err = r.driver.ReadRecoveryPane(name.PaneID(a.Ref.Pane))
		}
		if err != nil {
			if r.watch.Record.Begin(*req, now) {
				return r.preparationFailed(s.Run, req.Member(), now, err)
			}
			return err
		}
		if r.watch.Record.MayClaim(req, observed, now) {
			return r.startLocked(ctx, s.Run, *req, a, observed, now, recorder)
		}
		for i := range observations {
			if observations[i].Member() == req.Member() {
				observations[i].Busy = true
				break
			}
		}
		req = r.watch.Record.Step(s.Run.Staffing().Ref(), s.Instance, now, observations)
	}
	return nil
}

func (r *turnRecovery) preparationFailed(run staffingfile.Reading, member string, now time.Time, err error) error {
	r.watch.Record.Retry(member, now)
	return errors.Join(err, r.save(run))
}

func (r *turnRecovery) startLocked(ctx context.Context, run staffingfile.Reading, req recovery.Request, a staffing.Agent, observed recovery.PaneObservation, now time.Time, recorder *sessionlog.Recorder) error {
	start, ok := r.startFor(run.Name(), run.Staffing(), a.Ref.Member.Name)
	if !ok || start.Kind != a.Kind {
		r.watch.Record.PrepareConversation(req, false, staffing.ConversationCheck{}, nil)
		return r.save(run)
	}
	if !r.watch.Record.Begin(req, now) {
		return nil
	}
	if err := r.save(run); err != nil {
		return r.preparationFailed(run, req.Member(), now, err)
	}
	selected, err := r.driver.RecoverySession(a.Ref)
	id := string(selected)
	if err != nil {
		return r.preparationFailed(run, req.Member(), now, err)
	}
	resume, ok := r.lookupResume(start.Kind)
	if !ok || id == "" {
		r.watch.Record.PrepareConversation(req, ok, checkedConversation(id, false, nil), nil)
		return r.save(run)
	}
	_, found, err := findResumeAlternatives(ctx, start, resume, nil, id, true)
	if err != nil {
		return r.preparationFailed(run, req.Member(), now, err)
	}
	check := checkedConversation(id, found, nil)
	var alternatives []string
	if !check.Stored() {
		alternatives = r.alternatives(ctx, run, start, resume, id)
	}
	if !r.watch.Record.PrepareConversation(req, true, check, alternatives) {
		return r.save(run)
	}
	start.Resume = &staffing.Resume{Args: resume.Args(id), SessionKind: "id", SessionValue: id}
	r.watch.Record.RecordRestart(req.Member(), check.Ref())
	if err := r.save(run); err != nil {
		return r.preparationFailed(run, req.Member(), now, err)
	}
	pane, result, err := r.driver.ReplaceRecoveryPane(observed, &start, true,
		func(current staffing.Agent, request staffing.ReplacementRequest) recovery.ReplacementApproval {
			return r.watch.Record.ApproveReplacement(req, current, request, observed, check, a.Conversation.Active())
		})
	if r.watch.Record.AcceptReplacement(req, result) {
		if saveErr := r.save(run); saveErr != nil {
			return errors.Join(err, saveErr)
		}
		if err != nil {
			return err
		}
	}
	if err != nil {
		if r.watch.Record.ReplacementFailed(req, err, now) {
			err = nil
		}
		return errors.Join(err, r.save(run))
	}
	if r.out != nil {
		fmt.Fprint(r.out, i18n.Tf("turns.recovery_restarted", req.Member(), id, r.watch.Record.Members[req.Member()].Try, recovery.MaxTries))
	}
	if recorder != nil {
		recorder.Start(r.driver, &start, pane, now, "")
	}
	return nil
}

func (r *turnRecovery) startFor(team name.TeamName, launch *staffing.Launch, member string) (staffing.MemberStart, bool) {
	for _, start := range r.resolved.Starts {
		if start.Name.String() == member {
			return start, true
		}
	}
	for _, worker := range launch.Registration().Hires {
		if worker.Name == member {
			short := name.ShortIn(observedname.Observe(member), team.Observation()).String()
			start, err := spawn.Plan(team, r.resolved.Starts, r.resolved.Profiles, short, worker.Purpose, "", worker.From)
			if err != nil {
				return staffing.MemberStart{}, false
			}
			wireStart(start, team.String())
			return *start, true
		}
	}
	return staffing.MemberStart{}, false
}

func (r *turnRecovery) alternatives(ctx context.Context, run staffingfile.Reading, start staffing.MemberStart, resume harness.Resume, id string) []string {
	log, err := openSessionLog()
	if err != nil {
		return nil
	}
	history, err := log.ResumeSessions(run.Name(), r.resolved.Project)
	if err != nil {
		return nil
	}
	alternatives, _, err := findResumeAlternatives(ctx, start, resume, history.Previous[start.Name.String()], id, false)
	if err != nil {
		return nil
	}
	return alternatives
}

// earlierDeadline combines the independent turn and recovery wakeups.
func earlierDeadline(a, b time.Time) time.Time {
	if a.IsZero() || !b.IsZero() && b.Before(a) {
		return b
	}
	return a
}
