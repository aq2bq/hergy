package app

import (
	"context"

	"github.com/aq2bq/hergy/internal/display"
	"github.com/aq2bq/hergy/internal/staffing"
	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"

	harness "github.com/aq2bq/hergy/internal/agentcli"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/staffing/startrequest"
	"github.com/aq2bq/hergy/internal/staffing/statefile/sessionlog"
)

func resumeOverrides(r *Resolved, selections []startrequest.ResumeOverride) (map[string]staffing.ConversationSelection, error) {
	out := make(map[string]staffing.ConversationSelection, len(selections))
	for _, selection := range selections {
		member, err := r.Member(selection.Member)
		if err != nil {
			return nil, err
		}
		key := member.Name.String()
		choice := staffing.ConversationSelection{Ref: staffing.ConversationRef(selection.ID)}
		if previous, exists := out[key]; exists && previous.ConflictsWith(choice) {
			return nil, i18n.Errorf("up.resume.conflicting_choices", member.Short.String())
		}
		out[key] = choice
	}
	return out, nil
}

func planResume(ctx context.Context, in StartInput, r *Resolved) ([]display.MemberResume, error) {
	overrides, err := resumeOverrides(r, in.ResumeOverrides)
	if err != nil {
		return nil, refuse("invalid", err)
	}
	log, err := sessionlog.Open()
	if err != nil {
		return nil, i18n.Errorf("up.resume.read_failed", err)
	}
	previous, err := log.ResumeSessions(r.ModelInstanceName(), r.Project)
	if err != nil {
		return nil, i18n.Errorf("up.resume.read_failed", err)
	}
	plan := make([]display.MemberResume, 0, len(r.Starts))
	for _, start := range r.Starts {
		latest, observed := previous.Latest[start.Name.String()]
		resume, supported := harness.Lookup(start.Kind).Resume()
		var override *staffing.ConversationSelection
		if explicit, ok := overrides[start.Name.String()]; ok {
			override = &explicit
		}
		choice := staffing.ChooseStartConversation(start.Kind, supported, staffing.ConversationKey(latest), observed, override)
		plan = append(plan, checkResumeChoice(ctx, in, start, choice, resume, previous.Previous[start.Name.String()]))
	}
	return plan, ctx.Err()
}

func checkResumeChoice(ctx context.Context, in StartInput, start staffing.MemberStart, choice staffing.StartConversation,
	resume harness.Resume, prior []sessionlog.SessionID) display.MemberResume {
	var alternatives []string
	if selected, resumes, needed := choice.ResumeLookupTarget(); resume != nil && needed {
		var check staffing.ConversationCheck
		alternatives, check, _ = readResumeStorage(ctx, start, resume, prior, selected, resumes)
		choice = choice.WithStorage(check)
	}
	return display.NewMemberResume(start.Name.String(), start.Short.String(), in.Command, choice, alternatives)
}

func readResumeStorage(ctx context.Context, start staffing.MemberStart, resume harness.Resume, prior []sessionlog.SessionID,
	selected staffing.ConversationRef, checkSelected bool) ([]string, staffing.ConversationCheck, error) {
	candidates := staffing.ResumeCandidates(start.Kind, sessionlog.ConversationKeys(prior), selected, checkSelected)
	var ids []string
	for _, id := range candidates {
		ids = append(ids, string(id))
	}
	found, err := resume.Find(ctx, staffingrex.SessionEnvironment(start), ids)
	return staffing.StoredResumeAlternatives(candidates, found, selected),
		staffing.ObserveConversationStorage(selected, found[string(selected)], err), err
}

func prepareResume(ctx context.Context, in StartInput, plan *Plan) error {
	if !in.Resume {
		return nil
	}
	members, err := planResume(ctx, in, plan.Resolved)
	if err != nil {
		return err
	}
	plan.Resume = members
	choices := make([]staffing.StartConversation, len(members))
	for i, member := range members {
		choices[i] = member.Choice()
		choice, selected := choices[i].Selected()
		if selected {
			resume, _ := harness.Lookup(plan.Members[i].Kind).Resume()
			plan.Members[i].Resume = &staffing.Resume{
				Args: resume.Args(choice.Value), SessionKind: choice.Kind, SessionValue: choice.Value,
			}
		}
	}
	reason := staffing.StartResumeBlocked(choices)
	if reason == staffing.ResumeNotBlocked {
		return nil
	}
	plan.Next = ""
	if in.Dry {
		return nil
	}
	emit(in.Observe, Event{Plan: plan})
	return refuse("invalid", display.ResumeBlockError(reason))
}
