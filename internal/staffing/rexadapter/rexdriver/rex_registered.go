package rexdriver

import (
	"context"

	"github.com/aq2bq/hergy/internal/domain/agentkind"

	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/rexclient"
	"github.com/aq2bq/hergy/internal/rexclient/rexid"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/staffing/statefile"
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

// ReplaceApprovedPane executes a registered replacement, with the caller
// authorizing reservation and checking the old pane before placing its replacement.
func (r *Rex) ReplaceApprovedPane(pane name.PaneID, member *staffing.MemberStart, inheritFocus bool,
	begin func(*staffing.Launch, staffing.Agent, staffing.ReplacementRequest, staffing.InvocationID, agentkind.Kind) error,
	verify func(rexid.Block) error) (name.PaneID, staffing.ReplacementResult, error) {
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
	if member.Resume == nil || member.Resume.SessionValue == "" || old.Label != member.Name.String() || begin == nil || verify == nil {
		return "", staffing.ReplacementResult{}, errRexLayout
	}
	return r.replaceBlock(old, member, inheritFocus && view.focuses(old.BlockID), func() (statefile.RexAttempt, error) {
		return r.store.ReplaceAttempt(r.team, r.generation, old, member.Kind, begin)
	}, func() error {
		return verify(block)
	})
}
