package rexdriver

import (
	"context"

	"errors"
	"time"

	"github.com/aq2bq/hergy/internal/domain/instructions"
	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/rexclient"
	"github.com/aq2bq/hergy/internal/rexclient/rexid"
	"github.com/aq2bq/hergy/internal/staffing"
)

// Context is the context of the attached launch operation.
func (r *Rex) Context() context.Context { return r.ctx }

// ResolveRegisteredBlock finds the Rex block that matches the current placement.
func (r *Rex) ResolveRegisteredBlock(pane name.PaneID) (rexid.Block, error) {
	return r.blockFor(pane)
}

// ReadBlock reads one fact from Rex within the selected workspace.
func (r *Rex) ReadBlock(block rexid.Block, method string, out any) error {
	return rexclient.BlockCall(r.call, r.session.String(), block.String(), method, struct{}{}, out)
}

// CaptureBlock reads a complete screen as text or native terminal content.
func (r *Rex) CaptureBlock(block rexid.Block, format string) (string, error) {
	return rexFromControl(r, func(call func(string, any, any) error) (string, error) {
		return rexclient.FormatAs(func(method string, args, out any) error {
			return call(terminalMethod+method, map[string]any{"session_id": r.session.String(), "block_id": block.String(), "args": args}, out)
		}, func() bool { return true }, format)
	})
}

// RegisteredAgent returns the exact invocation in the current launch.
func (r *Rex) RegisteredAgent(ref staffing.AgentRef) (staffing.Agent, error) {
	state, err := r.current()
	if err != nil {
		return staffing.Agent{}, err
	}
	agent, exists := state.Staffing().CurrentAgent(ref)
	if !exists {
		return staffing.Agent{}, staffing.ErrRunChanged
	}
	return agent, nil
}

// ReplaceApprovedPane reserves the invocation under Recovery's approval and
// confirms a fresh observation before placing its replacement.
//
//hergy:reference internal/recovery/rexadapter
func (r *Rex) ReplaceApprovedPane(pane, caller name.PaneID, member *staffing.MemberStart, inheritFocus bool,
	approval staffing.RecoveryReplacement,
	observe func(rexid.Block) (staffing.ReplacementObservation, error)) (name.PaneID, staffing.ReplacementResult, error) {
	view, run, err := r.observation()
	if err != nil {
		return "", staffing.ReplacementResult{}, err
	}
	block, err := rexid.ParseBlock(pane.String())
	if err != nil {
		return "", staffing.ReplacementResult{}, err
	}
	old, err := rexPlacement(view, run, pane)
	if err != nil {
		return "", staffing.ReplacementResult{}, err
	}
	if member.Resume == nil || member.Resume.SessionValue == "" || old.Label != member.Name.String() || !approval.Valid() || observe == nil {
		return "", staffing.ReplacementResult{}, errRexLayout
	}
	focus := inheritFocus && view.focuses(old.BlockID)
	attempt, confirmation, err := r.store.ReplaceAttempt(r.team, r.generation, old, staffing.PaneRef(caller), member.Kind, approval)
	if err != nil {
		return "", staffing.ReplacementResult{}, err
	}
	program, env, err := r.planReplacement(old, member, attempt)
	if err != nil {
		return "", staffing.ReplacementResult{}, err
	}
	fresh, err := observe(block)
	if err == nil {
		err = confirmation.ConfirmPane(fresh, time.Now())
	}
	if err != nil {
		if program.Discard != nil {
			_ = program.Discard()
		}
		return "", staffing.ReplacementResult{}, errors.Join(err, r.store.CancelRexAttempt(r.team, r.generation, attempt, old))
	}
	attempt.SessionID = member.Resume.SessionValue
	if delivery := member.Instructions; delivery != nil && delivery.Method != instructions.Message {
		attempt.ReplayedInstructions = true
	}
	return r.placeReplacement(old, member, attempt, focus, program, env)
}
