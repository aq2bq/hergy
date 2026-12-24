package ops

import (
	"context"
	"strings"

	"github.com/aq2bq/hergy/internal/staffing"

	harness "github.com/aq2bq/hergy/internal/agentcli"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/staffing/statefile/sessionlog"
	"github.com/aq2bq/hergy/internal/startrequest"
)

// MemberResume is a member's checked choice and recovery commands.
type MemberResume struct {
	Name         string
	Alternatives []string
	choice       staffing.StartConversation
}

// Description describes the launch decision, including the checked ID.
func (m MemberResume) Description() string {
	conversation, selected := m.choice.Selected()
	if selected {
		return resumeWithID(i18n.T("up.resume.resume"), conversation.Value)
	}
	reason := m.choice.Reason()
	if m.choice.Blocked() {
		return resumeWithID(i18n.T("up.resume."+string(reason)), conversation.Value)
	}
	if reason == staffing.FreshRequested {
		return i18n.Tf("up.resume.start_fresh", "--fresh")
	}
	return i18n.Tf("up.resume.start_fresh", i18n.T("up.resume."+string(reason)))
}

func resumeWithID(reason, id string) string {
	if id == "" {
		return reason
	}
	return reason + " (" + id + ")"
}

func resumeOverrides(r *Resolved, selections []startrequest.ResumeOverride) (map[string]startrequest.ResumeOverride, error) {
	out := make(map[string]startrequest.ResumeOverride, len(selections))
	for _, selection := range selections {
		member, err := r.Member(selection.Member)
		if err != nil {
			return nil, err
		}
		key := member.Name.String()
		if previous, exists := out[key]; exists && (previous.ID == "") != (selection.ID == "") {
			return nil, i18n.Errorf("up.resume.conflicting_choices", member.Short.String())
		}
		out[key] = selection
	}
	return out, nil
}

func planResume(ctx context.Context, in StartInput, r *Resolved) ([]MemberResume, error) {
	overrides, err := resumeOverrides(r, in.ResumeOverrides)
	if err != nil {
		return nil, refuse("invalid", err)
	}
	log, err := openSessionLog()
	if err != nil {
		return nil, i18n.Errorf("up.resume.read_failed", err)
	}
	previous, err := log.ResumeSessions(r.ModelTeamName(), r.Project)
	if err != nil {
		return nil, i18n.Errorf("up.resume.read_failed", err)
	}
	plan := make([]MemberResume, 0, len(r.Starts))
	for _, start := range r.Starts {
		latest, observed := previous.Latest[start.Name.String()]
		resume, supported := harness.Lookup(start.Kind).Resume()
		var override *staffing.ConversationSelection
		if explicit, ok := overrides[start.Name.String()]; ok {
			override = &staffing.ConversationSelection{Ref: staffing.ConversationRef(explicit.ID)}
		}
		choice := staffing.ChooseStartConversation(start.Kind, supported, staffing.ConversationKey(latest), observed, override)
		plan = append(plan, checkResumeChoice(ctx, in, start, choice, resume, previous.Previous[start.Name.String()]))
	}
	return plan, ctx.Err()
}

func checkResumeChoice(ctx context.Context, in StartInput, start staffing.MemberStart, choice staffing.StartConversation,
	resume harness.Resume, prior []sessionlog.SessionID) MemberResume {
	result := MemberResume{Name: start.Name.String(), choice: choice}
	selected, resumes := choice.Selected()
	if resume == nil || !resumes && !choice.Blocked() {
		return result
	}
	alternatives, found, err := findResumeAlternatives(ctx, start, resume, prior, selected.Value, resumes)
	if resumes {
		check := checkedConversation(selected.Value, found, err)
		result.choice = choice.WithStorage(check)
		if check.Stored() {
			return result
		}
	}
	for _, id := range alternatives {
		result.Alternatives = append(result.Alternatives, resumeAlternative(in, start.Short.String(), id))
	}
	return result
}

func checkedConversation(id string, found bool, err error) staffing.ConversationCheck {
	state := staffing.ConversationMissing
	switch {
	case found:
		state = staffing.ConversationStored
	case err != nil:
		state = staffing.ConversationReadFailed
	}
	return staffing.CheckConversation(staffing.ConversationRef(id), state)
}

// findResumeAlternatives keeps the first occurrence in newest-first history.
// The selected session can be checked in the same storage lookup.
func findResumeAlternatives(ctx context.Context, start staffing.MemberStart, resume harness.Resume, prior []sessionlog.SessionID, selected string, checkSelected bool) ([]string, bool, error) {
	history := make([]staffing.ConversationKey, 0, len(prior))
	for _, key := range prior {
		history = append(history, staffing.ConversationKey(key))
	}
	candidates := staffing.ResumeCandidates(start.Kind, history, staffing.ConversationRef(selected), checkSelected)
	var ids []string
	for _, id := range candidates {
		ids = append(ids, string(id))
	}
	found, err := resume.Find(ctx, start, ids)
	var alternatives []string
	for _, id := range ids {
		if id != selected && found[id] {
			alternatives = append(alternatives, id)
		}
	}
	return alternatives, found[selected], err
}

func resumeAlternative(in StartInput, member, id string) string {
	option := "--resume-from '" + strings.ReplaceAll(member+"="+id, "'", `'\''`) + "'"
	if in.Command == "" {
		return option
	}
	return in.Command + " " + option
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
	var canStart, blocked bool
	for i, member := range members {
		choice, selected := member.choice.Selected()
		if selected {
			resume, _ := harness.Lookup(plan.Members[i].Kind).Resume()
			plan.Members[i].Resume = &staffing.Resume{
				Args: resume.Args(choice.Value), SessionKind: choice.Kind, SessionValue: choice.Value,
			}
		}
		canStart = canStart || member.choice.AllowsStart()
		blocked = blocked || member.choice.Blocked()
	}
	if canStart && !blocked {
		return nil
	}
	plan.Next = ""
	if in.Dry {
		return nil
	}
	emit(in.Observe, Event{Plan: plan})
	if blocked {
		return refuse("invalid", i18n.Errorf("up.resume.blocked"))
	}
	return refuse("invalid", i18n.Errorf("up.resume.none"))
}
