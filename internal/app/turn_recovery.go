package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/aq2bq/hergy/internal/staffing"

	harness "github.com/aq2bq/hergy/internal/agentcli"
	"github.com/aq2bq/hergy/internal/display"
	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"

	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"

	"github.com/aq2bq/hergy/internal/recovery"
	recoveryrex "github.com/aq2bq/hergy/internal/recovery/rexadapter"
	recoveryfile "github.com/aq2bq/hergy/internal/recovery/statefile"
	"github.com/aq2bq/hergy/internal/staffing/statefile/sessionlog"
)

type recoveryDriver interface {
	ReadRecoveryPane(name.PaneID) (recovery.PaneObservation, error)
	recoveryrex.LivePaneReader
	ReplaceRecoveryPane(recovery.PaneObservation, *staffing.MemberStart, bool,
		staffing.RecoveryReplacement) (name.PaneID, staffing.ReplacementResult, error)
}

type turnRecovery struct {
	resolved     *Resolved
	out          io.Writer
	driver       recoveryDriver
	sessions     staffingrex.Sessions
	lookupResume func(agentkind.Kind) (harness.Resume, bool)
	store        staffingfile.Store
	watch        *recoveryfile.Watch
	logPresence  map[staffing.AgentRef]recovery.Presence
}

func (r *turnRecovery) save(run staffingfile.Reading) error {
	return r.saveGeneration(run.Name(), run.Generation())
}

func (r *turnRecovery) interrupted(teamInstance name.InstanceName, generation staffing.LaunchRef) error {
	if !r.watch.Record.ObservationInterrupted(generation) {
		return nil
	}
	return r.saveGeneration(teamInstance, generation)
}

func (r *turnRecovery) saveGeneration(teamInstance name.InstanceName, generation staffing.LaunchRef) error {
	return r.store.WithGeneration(teamInstance, generation, func(staffingfile.Reading) error {
		return r.watch.Save()
	})
}

func (r *turnRecovery) step(ctx context.Context, s turnObservation, now time.Time, recorder *sessionlog.Recorder) (deadline time.Time, err error) {
	if !r.watch.Record.CanReview(s.Instance) {
		return deadline, nil
	}
	before := r.watch.Record.Snapshot()
	defer func() { r.logChanges(before, s.Recovery, now) }()
	launch := s.Run.Staffing()
	observations, live := recoveryrex.ObserveLive(r.driver, r.watch.Record, launch, s.Instance, s.Recovery, func(member string) (staffing.MemberStart, bool) {
		return r.startFor(s.Run.Name(), launch, member)
	})
	s.Recovery = observations
	req := r.watch.Record.Step(launch.Ref(), s.Instance, now, s.Recovery)
	r.watch.ReleaseWhenIdle()
	defer func() { deadline = r.watch.Record.NextReview(s.Recovery, now) }()
	if r.watch.ChangedSince(before) {
		if err := r.save(s.Run); err != nil {
			return deadline, err
		}
	}
	if req == nil {
		return deadline, nil
	}
	return deadline, r.restart(ctx, s, req, now, recorder, live)
}

func (r *turnRecovery) logChanges(before recovery.Record, observed []recovery.Observation, now time.Time) {
	if r.out == nil {
		return
	}
	presence := make(map[staffing.AgentRef]recovery.Presence, len(observed))
	for _, observation := range observed {
		presence[observation.Agent] = observation.Presence
	}
	display.WriteRecoveryChanges(r.out, r.watch.Record.Changes(before, now, r.logPresence, presence))
	r.logPresence = presence
}

func (r *turnRecovery) restart(ctx context.Context, s turnObservation, req *recovery.Request, now time.Time, recorder *sessionlog.Recorder, live map[string]recovery.PaneObservation) error {
	locked, err := r.watch.TryRestart()
	if err != nil || !locked {
		return err
	}
	defer r.watch.ReleaseWhenIdle()
	for req, a := range r.watch.Record.ReviewCandidates(s.Run.Staffing(), req, s.Recovery, now) {
		observed, ready := live[req.Member()]
		if !ready {
			observed, err = r.driver.ReadRecoveryPane(name.PaneID(a.Ref.Pane))
		}
		if err != nil {
			if r.watch.Record.ObservationFailed(*req, now) {
				return errors.Join(err, r.save(s.Run))
			}
			return err
		}
		if r.watch.Record.MayClaim(req, observed, now) {
			return r.startLocked(ctx, s.Run, *req, a, observed, now, recorder)
		}
	}
	return nil
}

func (r *turnRecovery) preparationFailed(run staffingfile.Reading, member string, now time.Time, err error) error {
	r.watch.Record.Retry(member, now)
	return errors.Join(err, r.save(run))
}

func (r *turnRecovery) startLocked(ctx context.Context, run staffingfile.Reading, req recovery.Request, a staffing.Agent, observed recovery.PaneObservation, now time.Time, recorder *sessionlog.Recorder) error {
	start, ok := r.startFor(run.Name(), run.Staffing(), a.Ref.Member.Name)
	if !a.MatchesRecoveryStart(start, ok) {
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
	if !r.watch.Record.ReviewConversation(req, selected, ok) {
		return r.save(run)
	}
	_, check, err := readResumeStorage(ctx, start, resume, nil, selected, true)
	if err != nil {
		return r.preparationFailed(run, req.Member(), now, err)
	}
	var alternatives []string
	if !check.Stored() {
		alternatives = r.alternatives(ctx, run, start, resume, selected)
	}
	if !r.watch.Record.PrepareConversation(req, true, check, alternatives) {
		return r.save(run)
	}
	start.Resume = &staffing.Resume{Args: resume.Args(id), SessionKind: "id", SessionValue: id}
	r.restoreInstructions(run.Staffing(), &start)
	r.watch.Record.RecordRestart(req.Member(), check.Ref())
	if err := r.save(run); err != nil {
		return r.preparationFailed(run, req.Member(), now, err)
	}
	approval := r.watch.Record.PrepareReplacement(req, observed, check, a.Conversation.Active())
	pane, result, err := r.driver.ReplaceRecoveryPane(observed, &start, true, approval)
	completion := r.watch.Record.CompletePlacement(req, result, err, now)
	if completion.Save {
		if saveErr := r.save(run); saveErr != nil {
			return errors.Join(completion.Err, saveErr)
		}
	}
	if !completion.Announce {
		return completion.Err
	}
	if r.out != nil {
		display.WriteRecoveryRestarted(r.out, req.Member(), id, r.watch.Record.Members[req.Member()].Try)
	}
	if recorder != nil {
		recorder.Start(r.sessions, &start, pane, now, sessionlog.NoReason)
	}
	return nil
}

func (r *turnRecovery) restoreInstructions(launch *staffing.Launch, start *staffing.MemberStart) {
	body, lang := launch.RecoveryInstructions(start.Name.String())
	if body == "" {
		return
	}
	staffingrex.PrepareInstructions(start, body, lang)
	if delivery := start.Instructions; delivery != nil && delivery.Reason != "" && r.out != nil {
		fmt.Fprintln(r.out, i18n.Tf("recovery.instructions_unavailable", start.Name, delivery.ReasonDetail))
	}
}

func (r *turnRecovery) startFor(teamInstance name.InstanceName, launch *staffing.Launch, member string) (staffing.MemberStart, bool) {
	plan := launch.RecoveryStart(teamInstance, r.resolved.Starts, member)
	if plan.Configured != nil {
		return *plan.Configured, true
	}
	if plan.Hired == nil {
		return staffing.MemberStart{}, false
	}
	start, err := prepareProfileHire(r.resolved, teamInstance,
		plan.Hired.Short, plan.Hired.Purpose, "", plan.Hired.From)
	if err != nil {
		return staffing.MemberStart{}, false
	}
	return *start, true
}

func (r *turnRecovery) alternatives(ctx context.Context, run staffingfile.Reading, start staffing.MemberStart, resume harness.Resume, id staffing.ConversationRef) []string {
	log, err := sessionlog.Open()
	if err != nil {
		return nil
	}
	history, err := log.ResumeSessions(run.Name(), r.resolved.Project)
	if err != nil {
		return nil
	}
	alternatives, _, err := readResumeStorage(ctx, start, resume, history.Previous[start.Name.String()], id, false)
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
