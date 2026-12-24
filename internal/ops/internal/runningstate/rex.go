package runningstate

import (
	"fmt"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/ops/internal/terminal/rexid"
	"github.com/aq2bq/hergy/internal/recovery"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/staffing/statefile"
)

// RexAttempt is the adapter's view of a staged or placed invocation.
type RexAttempt = statefile.RexAttempt

// RexAttempt projects the staged or placed invocation of a member.
func (s State) RexAttempt(label string) (RexAttempt, bool) {
	if s.model == nil {
		return RexAttempt{}, false
	}
	attempt, ok := s.model.Invocation(label)
	return statefile.FromAttempt(attempt), ok
}

// RexAttempts returns independent views of all current registrations.
func (s State) RexAttempts() []RexAttempt {
	if s.model == nil {
		return nil
	}
	invocations := s.model.Registration().Invocations
	out := make([]RexAttempt, 0, len(invocations))
	for _, a := range invocations {
		out = append(out, statefile.FromAttempt(a))
	}
	return out
}

// ErrRunChanged reports that an operation's registration has been superseded.
var ErrRunChanged = staffing.ErrRunChanged

// NewRexAttempt assigns an invocation ID before the terminal places its pane.
func (s Store) NewRexAttempt(team name.TeamName, gen Generation, label string, kind agentkind.Kind) (RexAttempt, error) {
	return s.StageMemberStart(team, gen, label, kind, staffing.ConversationSelection{})
}

// StageMemberStart records the chosen conversation before Rex starts the process.
func (s Store) StageMemberStart(team name.TeamName, gen Generation, label string, kind agentkind.Kind, resume staffing.ConversationSelection) (RexAttempt, error) {
	return s.reserveRexAttempt(team, gen, label, kind, RexAttempt{}, resume, nil)
}

// ReplaceRexAttempt checks and reserves the exact old invocation under the generation lock.
func (s Store) ReplaceRexAttempt(team name.TeamName, gen Generation, previous RexAttempt, kind agentkind.Kind) (RexAttempt, error) {
	if previous.ID == "" || previous.BlockID == "" {
		return RexAttempt{}, ErrRunChanged
	}
	return s.reserveRexAttempt(team, gen, previous.Label, kind, previous, staffing.ConversationSelection{}, nil)
}

// ReplaceRecoveryAttempt obtains Recovery's approval on the live registration
// after Staffing issues the request and before the request is consumed.
func (s Store) ReplaceRecoveryAttempt(team name.TeamName, gen Generation, previous RexAttempt, kind agentkind.Kind,
	approve func(staffing.Agent, staffing.ReplacementRequest) recovery.ReplacementApproval) (RexAttempt, error) {
	if previous.ID == "" || previous.BlockID == "" || approve == nil {
		return RexAttempt{}, ErrRunChanged
	}
	return s.reserveRexAttempt(team, gen, previous.Label, kind, previous, staffing.ConversationSelection{}, approve)
}

func (s Store) reserveRexAttempt(team name.TeamName, gen Generation, label string, kind agentkind.Kind, previous RexAttempt, resume staffing.ConversationSelection,
	approve func(staffing.Agent, staffing.ReplacementRequest) recovery.ReplacementApproval) (RexAttempt, error) {
	a := RexAttempt{ID: s.newInvocation(), Label: label, Kind: kind}
	err := s.mutateRex(team, gen, func(l *staffing.Launch) error {
		if previous.ID == "" {
			_, err := l.Stage(label, staffing.InvocationID(a.ID), kind, resume)
			return err
		}
		current, found := l.AgentAt(label, staffing.InvocationID(previous.ID), staffing.PaneRef(previous.BlockID))
		if !found {
			return staffing.ErrRunChanged
		}
		request, ok := l.RequestReplacement(current.Ref)
		if !ok {
			return staffing.ErrRunChanged
		}
		if approve != nil {
			_, err := approve(current, request).Begin(l, staffing.InvocationID(a.ID), kind)
			return err
		}
		_, err := l.BeginReplacement(request, staffing.InvocationID(a.ID), kind)
		return err
	})
	return a, err
}

// CancelRexAttempt discards a request that did not place a pane.
func (s Store) CancelRexAttempt(team name.TeamName, gen Generation, a, previous RexAttempt) error {
	return s.mutateRex(team, gen, func(l *staffing.Launch) error {
		return l.Cancel(startRequest(l, a), statefile.ToAttempt(previous))
	})
}

// RestoreRexAttempt restores the previous registration after rollback closes the new pane.
func (s Store) RestoreRexAttempt(team name.TeamName, gen Generation, replacement, previous RexAttempt) error {
	return s.mutateRex(team, gen, func(l *staffing.Launch) error {
		return l.RollBack(statefile.ToAttempt(replacement), statefile.ToAttempt(previous))
	})
}

// PlaceRexAttempt attaches Rex's returned pane and window to the request.
func (s Store) PlaceRexAttempt(team name.TeamName, gen Generation, a RexAttempt, window rexid.Window, block rexid.Block) error {
	return s.mutateRex(team, gen, func(l *staffing.Launch) error {
		return l.Place(startRequest(l, a), window.String(), staffing.PaneRef(block.String()), staffing.ConversationRef(a.SessionID))
	})
}

func startRequest(l *staffing.Launch, a RexAttempt) staffing.StartRequest {
	return staffing.StartRequest{Member: l.Member(a.Label), ID: staffing.InvocationID(a.ID), Kind: a.Kind,
		Resume: staffing.ConversationSelection{Ref: staffing.ConversationRef(a.SessionID)}}
}

// ObserveRexTurn records the conversation reported by the addressed invocation.
func (s Store) ObserveRexTurn(team name.TeamName, generation, label, attempt, source string, block rexid.Block, sessionID string) (bool, error) {
	changed := false
	err := s.mutateRex(team, Generation{value: generation}, func(l *staffing.Launch) error {
		ref := staffing.AgentRef{Member: l.Member(label), ID: staffing.InvocationID(attempt), Pane: staffing.PaneRef(block.String())}
		var err error
		changed, err = l.ReportConversation(ref, source, staffing.ConversationRef(sessionID))
		return err
	})
	return changed && err == nil, err
}

// RecordTurnDone applies Staffing's admission rule before saving any report.
func (s Store) RecordTurnDone(team name.TeamName, signal staffing.TurnDoneSignal) (staffing.SignalDisposition, error) {
	disposition := staffing.DiscardSignal
	err := s.WithGeneration(team, Generation{value: string(signal.Launch)}, func(state State) error {
		l := state.model
		_, disposition = l.AcceptTurnDone(signal)
		if disposition != staffing.SignalAccepted && disposition != staffing.AwaitingPlacement {
			return nil
		}
		ref := staffing.AgentRef{Member: l.Member(signal.Label), ID: signal.ID, Pane: signal.Pane}
		changed, err := l.ReportConversation(ref, signal.Source, signal.ReportedConversation())
		if err != nil || !changed {
			return err
		}
		return s.writeLaunch(team, l)
	})
	return disposition, err
}

// ReplacementClosed records the new agent and any old pane still awaiting closure.
func (s Store) ReplacementClosed(team name.TeamName, gen Generation, r RexAttempt, oldClosed bool) (staffing.ReplacementResult, error) {
	var result staffing.ReplacementResult
	err := s.mutateRex(team, gen, func(l *staffing.Launch) error {
		ref := staffing.AgentRef{Member: l.Member(r.Label), ID: staffing.InvocationID(r.ID), Pane: staffing.PaneRef(r.BlockID)}
		var err error
		result, err = l.ReplacementClosed(ref, oldClosed)
		return err
	})
	if err != nil {
		return staffing.ReplacementResult{}, err
	}
	return result, nil
}

// RecordBootstrap appends the terminal's outcome against the current invocation.
func (s Store) RecordBootstrap(team name.TeamName, gen Generation, a RexAttempt, result staffing.ReceiptResult) error {
	return s.mutateRex(team, gen, func(l *staffing.Launch) error {
		return l.RecordBootstrap(a.Label, staffing.InvocationID(a.ID), staffing.PaneRef(a.BlockID), result)
	})
}

func (s Store) mutateRex(team name.TeamName, gen Generation, change func(*staffing.Launch) error) error {
	applied := false
	err := s.WithGeneration(team, gen, func(state State) error {
		if err := change(state.model); err != nil {
			return err
		}
		applied = true
		return s.writeLaunch(team, state.model)
	})
	if err == nil && !applied {
		return ErrRunChanged
	}
	return err
}

func validateRexAttempts(data snapshot) error {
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
func (s State) OwnedRexPanes() []RexAttempt {
	if s.model == nil {
		return nil
	}
	owned := s.model.OwnedInvocations()
	out := make([]RexAttempt, 0, len(owned))
	for _, a := range owned {
		out = append(out, statefile.FromAttempt(a))
	}
	return out
}
