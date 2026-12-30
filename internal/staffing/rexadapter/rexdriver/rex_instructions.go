package rexdriver

import (
	"time"

	harness "github.com/aq2bq/hergy/internal/agentcli"
	"github.com/aq2bq/hergy/internal/domain/instructions"
	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/staffing"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
	"github.com/aq2bq/hergy/internal/statefile"
)

func (r *Rex) checkApplyResume(previous staffingfile.RexAttempt, resume *staffing.Resume) error {
	if previous.ID != string(resume.Replaces.ID) || previous.BlockID != string(resume.Replaces.Pane) {
		return staffing.ErrRunChanged
	}
	observed, err := r.agent(previous)
	if err != nil {
		return err
	}
	_, kind, _, id := observed.Session.Parts()
	if kind != previous.Kind.String() || id == "" {
		agent, err := r.RegisteredAgent(resume.Replaces)
		if err != nil {
			return err
		}
		id = string(agent.Conversation.Active())
	}
	if id != resume.SessionValue {
		return staffing.ErrRunChanged
	}
	return nil
}

// RewriteMemberInstructions updates the file owned by the planned invocation.
func (r *Rex) RewriteMemberInstructions(input staffing.PromptInput, now func() time.Time) error {
	agent, err := r.RegisteredAgent(input.Agent)
	if err != nil {
		return err
	}
	if input.Operation != staffing.PromptFileUpdate || input.Delivery != instructions.File || input.SystemBody == "" {
		return staffing.ErrRunChanged
	}
	observed, err := r.Lookup(name.PaneID(agent.Ref.Pane))
	if err != nil {
		return err
	}
	if err := observed.Check(agent.Ref.Member.Name, agent.Kind); err != nil {
		return err
	}
	dir, err := statefile.DefaultDir()
	if err != nil {
		return err
	}
	return r.store.UpdateInstructionFile(r.team, input, now(), func() error {
		return harness.Lookup(agent.Kind).RewriteInstructions(dir, string(agent.Ref.ID), input.SystemBody)
	})
}
