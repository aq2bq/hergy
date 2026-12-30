package app

import (
	"context"

	harness "github.com/aq2bq/hergy/internal/agentcli"
	"github.com/aq2bq/hergy/internal/domain/instructions"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/staffing"
	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"
)

func prepareInstructionApply(ctx context.Context, running RunningInstance, read session, start staffing.MemberStart, plan staffing.Plan) (staffing.MemberStart, staffing.Plan) {
	lang := i18n.HandedLanguage()
	var warnings recordingWarnings
	body := teamPrompt(running.Built, lang, &warnings)(&start)
	want := instructions.NextTurn
	var choice staffing.StartConversation
	if plan.Action() == staffing.ResumeWithInstructions {
		want = instructions.Restart
		if current, found := running.state.Staffing().Agent(start.Name.String()); found {
			resume, supported := harness.Lookup(start.Kind).Resume()
			choice = chooseApplyConversation(ctx, current, read.Agents, start, resume, supported)
			if selected, ok := choice.Selected(); ok {
				start.Resume = &staffing.Resume{Args: resume.Args(selected.Value), SessionKind: selected.Kind,
					SessionValue: selected.Value, Replaces: current.Ref}
			}
		}
	}
	staffingrex.PrepareInstructions(&start, string(body), lang)
	return start, plan.WithInstructionCheck(start.Instructions != nil && start.Instructions.Refresh == want, choice)
}

func chooseApplyConversation(ctx context.Context, current staffing.Agent, live []staffingrex.Agent, start staffing.MemberStart, resume harness.Resume, supported bool) staffing.StartConversation {
	native := staffing.ConversationKey{Agent: current.Kind.String(), Kind: "id", Value: string(current.Conversation.Active())}
	for _, observed := range live {
		if observed.Name.String() != current.Ref.Member.Name || staffing.PaneRef(observed.PaneID) != current.Ref.Pane {
			continue
		}
		_, kind, format, ref := observed.Session.Parts()
		if kind == current.Kind.String() && ref != "" {
			native = staffing.ConversationKey{Agent: kind, Kind: format, Value: ref}
		}
		break
	}
	choice := staffing.ChooseStartConversation(start.Kind, supported, native, true, nil)
	if ref, selected, _ := choice.ResumeLookupTarget(); selected {
		_, check, _ := readResumeStorage(ctx, start, resume, nil, ref, true)
		choice = choice.WithStorage(check)
	}
	return choice
}
