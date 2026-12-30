package rexadapter

import (
	"github.com/aq2bq/hergy/internal/agentcli"
	"github.com/aq2bq/hergy/internal/staffing"
)

// SessionEnvironment gives native session storage the configured launch context.
func SessionEnvironment(start staffing.MemberStart) agentcli.SessionEnvironment {
	return agentcli.SessionEnvironment{Cwd: start.Cwd, Args: start.Args, Env: start.Env}
}

// LaunchInput gives a driver the profile and hook fields needed to start.
func LaunchInput(start *staffing.MemberStart) agentcli.LaunchInput {
	input := agentcli.LaunchInput{
		Kind: start.Kind, Short: start.Short.String(), Cwd: start.Cwd,
		Args: start.Args, Env: start.Env, Signal: agentcli.Signal(start.Signal), Instructions: start.Instructions,
	}
	if start.Resume != nil {
		input.ResumeArgs = start.Resume.Args
	}
	return input
}

// PrepareInstructions resolves one template member's rendered text into its
// startup input and driver delivery. Workers keep their task message.
func PrepareInstructions(start *staffing.MemberStart, body, lang string) {
	if start.From.String() == "" {
		delivery := agentcli.Lookup(start.Kind).PlanInstructions(LaunchInput(start), body, lang)
		start.Instructions = &delivery
	}
}

// WireStart records the driver's additions separately from the profile values.
func WireStart(start *staffing.MemberStart, teamInstance string, here agentcli.Here) {
	start.Signal = staffing.Signal(agentcli.Wire(LaunchInput(start), teamInstance, here))
}

// HookConversation checks a driver observation without confusing an unperformed
// check or a storage failure with a confirmed missing conversation.
func HookConversation(observed agentcli.ConversationObservation) staffing.ConversationCheck {
	ref := staffing.ConversationRef(observed.SessionID)
	switch {
	case !observed.Checked:
		return staffing.CheckConversation(ref, staffing.ConversationUnknown)
	case observed.Err != nil:
		return staffing.CheckConversation(ref, staffing.ConversationReadFailed)
	default:
		return staffing.ObserveConversationStorage(ref, observed.Found, nil)
	}
}
