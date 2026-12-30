package statefile

import (
	"fmt"
	"time"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/rexclient/rexid"
	"github.com/aq2bq/hergy/internal/staffing"
)

// RexAttempt projects a member invocation or the watcher registration.
func (s Reading) RexAttempt(label string) (RexAttempt, bool) {
	if s.model == nil {
		return RexAttempt{}, false
	}
	if watcher, ok := s.model.Watcher(); ok && watcher.Label == label {
		return fromWatcher(watcher), true
	}
	attempt, ok := s.model.Invocation(label)
	return FromAttempt(attempt), ok
}

// RexAttempts returns independent views of all current registrations.
func (s Reading) RexAttempts() []RexAttempt {
	if s.model == nil {
		return nil
	}
	invocations := s.model.Invocations()
	out := make([]RexAttempt, 0, len(invocations)+1)
	for _, a := range invocations {
		out = append(out, FromAttempt(a))
	}
	if watcher, ok := s.model.Watcher(); ok {
		out = append(out, fromWatcher(watcher))
	}
	return out
}

// ErrRunChanged reports that an operation's registration has been superseded.
var ErrRunChanged = staffing.ErrRunChanged

// NewRexAttempt assigns an invocation ID before the terminal places its pane.
func (s Store) NewRexAttempt(teamInstance name.InstanceName, gen staffing.LaunchRef, label string, kind agentkind.Kind) (RexAttempt, error) {
	return s.StageMemberStart(teamInstance, gen, label, kind, staffing.ConversationSelection{})
}

// StageMemberStart records the chosen conversation before Rex starts the process.
func (s Store) StageMemberStart(teamInstance name.InstanceName, gen staffing.LaunchRef, label string, kind agentkind.Kind, resume staffing.ConversationSelection) (RexAttempt, error) {
	attempt, _, err := s.reserveRexAttempt(teamInstance, gen, label, kind, RexAttempt{}, "", resume, nil)
	return attempt, err
}

// StageWatcher records a watcher request in the existing launch.
func (s Store) StageWatcher(teamInstance name.InstanceName, gen staffing.LaunchRef, label string) (RexAttempt, error) {
	a := RexAttempt{ID: s.newInvocation(), Label: label, Watcher: true}
	err := s.mutateRex(teamInstance, gen, func(l *staffing.Launch) error {
		return l.StageWatcher(label, staffing.WatcherRef(a.ID))
	})
	return a, err
}

// StageHire saves a hire and its first Rex request in one generation-checked write.
func (s Store) StageHire(teamInstance name.InstanceName, gen staffing.LaunchRef, hire staffing.Hire, kind agentkind.Kind) (RexAttempt, error) {
	attempt := RexAttempt{ID: s.newInvocation(), Label: hire.Name, Kind: kind, InitialHire: hire.Ref()}
	err := s.mutateRex(teamInstance, gen, func(l *staffing.Launch) error {
		return l.StageHire(hire, staffing.InvocationID(attempt.ID), kind)
	})
	return attempt, err
}

// StageMemberAfterPaneLoss starts a fresh invocation after the matching pane is
// confirmed gone. The latest registration is checked under the generation lock.
func (s Store) StageMemberAfterPaneLoss(teamInstance name.InstanceName, previous staffing.AgentRef, observed staffing.PaneClose, kind agentkind.Kind) (RexAttempt, error) {
	attempt := RexAttempt{ID: s.newInvocation(), Label: previous.Member.Name, Kind: kind}
	err := s.mutateRex(teamInstance, previous.Member.Launch, func(l *staffing.Launch) error {
		_, err := l.StageAfterPaneLoss(previous, observed, staffing.InvocationID(attempt.ID), kind)
		return err
	})
	return attempt, err
}

// ReplaceRexAttempt checks and reserves the exact old invocation under the generation lock.
func (s Store) ReplaceRexAttempt(teamInstance name.InstanceName, gen staffing.LaunchRef, previous RexAttempt, caller staffing.PaneRef, kind agentkind.Kind) (RexAttempt, error) {
	if previous.ID == "" || previous.BlockID == "" {
		return RexAttempt{}, ErrRunChanged
	}
	attempt, _, err := s.reserveRexAttempt(teamInstance, gen, previous.Label, kind, previous, caller, staffing.ConversationSelection{}, nil)
	return attempt, err
}

// ReplaceAttempt starts work against the exact registered invocation under
// the generation lock, and returns the confirmation for that reservation.
//
//hergy:reference internal/staffing/rexadapter/rexdriver
func (s Store) ReplaceAttempt(teamInstance name.InstanceName, gen staffing.LaunchRef, previous RexAttempt, caller staffing.PaneRef, kind agentkind.Kind,
	approval staffing.RecoveryReplacement) (RexAttempt, staffing.ReplacementConfirmation, error) {
	if previous.ID == "" || previous.BlockID == "" || !approval.Valid() {
		return RexAttempt{}, staffing.ReplacementConfirmation{}, ErrRunChanged
	}
	return s.reserveRexAttempt(teamInstance, gen, previous.Label, kind, previous, caller, staffing.ConversationSelection{}, &approval)
}

func (s Store) reserveRexAttempt(teamInstance name.InstanceName, gen staffing.LaunchRef, label string, kind agentkind.Kind, previous RexAttempt, caller staffing.PaneRef, resume staffing.ConversationSelection,
	approval *staffing.RecoveryReplacement) (RexAttempt, staffing.ReplacementConfirmation, error) {
	var confirmation staffing.ReplacementConfirmation
	a := RexAttempt{ID: s.newInvocation(), Label: label, Kind: kind}
	err := s.mutateRex(teamInstance, gen, func(l *staffing.Launch) error {
		if previous.ID == "" {
			_, err := l.Stage(label, staffing.InvocationID(a.ID), kind, resume)
			return err
		}
		current, found := l.AgentAt(label, staffing.InvocationID(previous.ID), staffing.PaneRef(previous.BlockID))
		if !found {
			return staffing.ErrRunChanged
		}
		request, err := l.RequestReplacement(current.Ref, caller)
		if err != nil {
			return err
		}
		if approval != nil {
			confirmation, err = approval.Begin(l, current, request, staffing.InvocationID(a.ID), kind)
			return err
		}
		_, err = l.BeginReplacement(request, staffing.InvocationID(a.ID), kind)
		return err
	})
	return a, confirmation, err
}

// CancelRexAttempt discards a request that did not place a pane.
func (s Store) CancelRexAttempt(teamInstance name.InstanceName, gen staffing.LaunchRef, a, previous RexAttempt) error {
	return s.mutateRex(teamInstance, gen, func(l *staffing.Launch) error {
		if a.Watcher {
			return l.CancelWatcher(staffing.WatcherRef(a.ID))
		}
		if a.InitialHire != (staffing.HireRef{}) {
			return l.CancelHire(a.InitialHire, staffing.InvocationID(a.ID))
		}
		return l.Cancel(startRequest(l, a), ToAttempt(previous))
	})
}

// RollBackReplacement settles the registration after the replacement pane's
// close attempt.
func (s Store) RollBackReplacement(teamInstance name.InstanceName, gen staffing.LaunchRef, replacement, previous RexAttempt, oldClose, newClose staffing.PaneCloseResult) (staffing.ReplacementResult, error) {
	var result staffing.ReplacementResult
	err := s.mutateRex(teamInstance, gen, func(l *staffing.Launch) error {
		var err error
		result, err = l.RollBack(ToAttempt(replacement), ToAttempt(previous), oldClose, newClose)
		return err
	})
	if err != nil {
		return staffing.ReplacementResult{}, err
	}
	return result, nil
}

// PlaceRexAttempt attaches Rex's returned pane and window to the request.
func (s Store) PlaceRexAttempt(teamInstance name.InstanceName, gen staffing.LaunchRef, a RexAttempt, window rexid.Window, block rexid.Block) error {
	return s.mutateRex(teamInstance, gen, func(l *staffing.Launch) error {
		if a.Watcher {
			return l.PlaceWatcher(staffing.WatcherRef(a.ID), staffing.PaneRef(block.String()), window.String())
		}
		return l.Place(startRequest(l, a), window.String(), staffing.PaneRef(block.String()), staffing.ConversationRef(a.SessionID))
	})
}

func startRequest(l *staffing.Launch, a RexAttempt) staffing.StartRequest {
	return staffing.StartRequest{Member: l.Member(a.Label), ID: staffing.InvocationID(a.ID), Kind: a.Kind,
		Resume: staffing.ConversationSelection{Ref: staffing.ConversationRef(a.SessionID)}}
}

// ObserveRexTurn records the conversation reported by the addressed invocation.
func (s Store) ObserveRexTurn(teamInstance name.InstanceName, generation, label, attempt, source string, block rexid.Block, sessionID string) (bool, error) {
	changed := false
	err := s.mutateRex(teamInstance, staffing.LaunchRef(generation), func(l *staffing.Launch) error {
		ref := staffing.AgentRef{Member: l.Member(label), ID: staffing.InvocationID(attempt), Pane: staffing.PaneRef(block.String())}
		var err error
		changed, err = l.ReportConversation(ref, agentkind.FromRecord(source), staffing.ConversationRef(sessionID))
		return err
	})
	return changed && err == nil, err
}

// RecordTurnDone applies Staffing's admission rule before saving any report.
func (s Store) RecordTurnDone(teamInstance name.InstanceName, signal staffing.TurnDoneSignal) (staffing.SignalDisposition, error) {
	disposition := staffing.DiscardSignal
	err := s.WithGeneration(teamInstance, signal.Launch, func(state Reading) error {
		l := state.model
		_, disposition = l.AcceptTurnDone(signal)
		if disposition != staffing.SignalAccepted && disposition != staffing.AwaitingPlacement {
			return nil
		}
		ref := staffing.AgentRef{Member: l.Member(signal.Label), ID: signal.ID, Pane: signal.Pane}
		changed, err := l.ReportConversation(ref, agentkind.FromRecord(signal.Source), signal.ReportedConversation())
		if err != nil || !changed {
			return err
		}
		return s.writeLaunch(teamInstance, l)
	})
	return disposition, err
}

// ReplacementClosed records the new agent and any old pane still awaiting closure.
func (s Store) ReplacementClosed(teamInstance name.InstanceName, gen staffing.LaunchRef, r RexAttempt, oldClose staffing.PaneCloseResult) (staffing.ReplacementResult, error) {
	var result staffing.ReplacementResult
	err := s.mutateRex(teamInstance, gen, func(l *staffing.Launch) error {
		ref := staffing.AgentRef{Member: l.Member(r.Label), ID: staffing.InvocationID(r.ID), Pane: staffing.PaneRef(r.BlockID)}
		if r.ReplayedInstructions {
			l.CarryRecoveredInstructions(ref)
		}
		var err error
		result, err = l.ReplacementClosed(ref, oldClose)
		return err
	})
	if err != nil {
		return staffing.ReplacementResult{}, err
	}
	return result, nil
}

// UpdateInstructionFile verifies the invocation and updates its private input and receipt
// while the registration is locked. An interrupted save can repeat the same file write.
func (s Store) UpdateInstructionFile(teamInstance name.InstanceName, input staffing.PromptInput, at time.Time, write func() error) error {
	return s.mutateRex(teamInstance, input.Agent.Member.Launch, func(l *staffing.Launch) error {
		changed, err := l.RecordPromptResult(input, staffing.ReceiptConfirmed, at)
		if err != nil {
			return err
		}
		if !changed {
			return ErrRunChanged
		}
		return write()
	})
}

// RecordPromptResult saves the prompt history and confirmed receipt together.
func (s Store) RecordPromptResult(teamInstance name.InstanceName, input staffing.PromptInput, result staffing.ReceiptResult, at time.Time) error {
	return s.locked(teamInstance, func() error {
		state, exists, err := s.Read(teamInstance)
		if err != nil {
			return err
		}
		if !exists || state.Generation() != input.Agent.Member.Launch {
			return ErrRunChanged
		}
		l := state.model
		changed, err := l.RecordPromptResult(input, result, at)
		if err != nil || !changed {
			return err
		}
		return s.writeLaunch(teamInstance, l)
	})
}

func (s Store) mutateRex(teamInstance name.InstanceName, gen staffing.LaunchRef, change func(*staffing.Launch) error) error {
	applied := false
	err := s.WithGeneration(teamInstance, gen, func(state Reading) error {
		if err := change(state.model); err != nil {
			return err
		}
		applied = true
		return s.writeLaunch(teamInstance, state.model)
	})
	if err == nil && !applied {
		return ErrRunChanged
	}
	return err
}

func validateRexAttempts(data LegacyRegistration) error {
	for label, a := range data.RexAttempts {
		if a.Label != label || a.ID == "" || (a.WindowID == "") != (a.BlockID == "") {
			return fmt.Errorf("invalid Rex placement for %q", label)
		}
		if a.WindowID != "" {
			if _, err := rexid.ParseWindow(a.WindowID); err != nil {
				return err
			}
		}
		for _, raw := range []string{a.BlockID, a.SeenBlockID} {
			if raw != "" {
				if _, err := rexid.ParseBlock(raw); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// OwnedRexPanes adds panes awaiting cleanup to the registration's placements.
func (s Reading) OwnedRexPanes() []RexAttempt {
	if s.model == nil {
		return nil
	}
	owned := s.model.OwnedInvocations()
	out := make([]RexAttempt, 0, len(owned)+1)
	for _, a := range owned {
		out = append(out, FromAttempt(a))
	}
	if watcher, ok := s.model.Watcher(); ok {
		out = append(out, fromWatcher(watcher))
	}
	return out
}
