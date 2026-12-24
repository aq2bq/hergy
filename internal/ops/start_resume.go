package ops

import (
	"context"
	"slices"
	"strings"

	"github.com/aq2bq/hergy/internal/staffing"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/ops/internal/harness"
	"github.com/aq2bq/hergy/internal/ops/internal/sessionlog"
	"github.com/aq2bq/hergy/internal/startrequest"
)

// MemberResume is a member's checked choice and recovery commands.
type MemberResume struct {
	Name         string
	Alternatives []string
	choice       resumeChoice
}

// Description describes the launch decision, including the checked ID.
func (m MemberResume) Description() string { return m.choice.description() }

type resumeChoice interface{ description() string }

type resumeSession sessionlog.SessionID

func (s resumeSession) description() string {
	return resumeWithID(i18n.T("up.resume.resume"), s.Value)
}

type freshStartReason string

const (
	noMemberRecord         freshStartReason = "up.resume.no_member_record"
	noSessionReference     freshStartReason = "up.resume.no_session_reference"
	agentKindChanged       freshStartReason = "up.resume.kind_changed"
	agentKindDoesNotResume freshStartReason = "up.resume.kind_unsupported"
)

func (r freshStartReason) description() string {
	return i18n.Tf("up.resume.start_fresh", i18n.T(string(r)))
}

type explicitFresh struct{}

func (explicitFresh) description() string {
	return i18n.Tf("up.resume.start_fresh", "--fresh")
}

type resumeBlocked struct {
	reason string
	id     string
}

func (b resumeBlocked) description() string {
	return resumeWithID(i18n.T(b.reason), b.id)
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
		choice := chooseResume(start, previous.Latest)
		if override, ok := overrides[start.Name.String()]; ok {
			choice = overrideResume(start, override)
		}
		plan = append(plan, checkResumeChoice(ctx, in, start, choice, previous.Previous[start.Name.String()]))
	}
	return plan, ctx.Err()
}

func chooseResume(start staffing.MemberStart, previous map[string]sessionlog.SessionID) resumeChoice {
	ref, recorded := previous[start.Name.String()]
	_, supported := harness.Lookup(start.Kind).Resume()
	switch {
	case !supported:
		return agentKindDoesNotResume
	case !recorded:
		return resumeBlocked{reason: string(noMemberRecord)}
	case ref.Value == "":
		return resumeBlocked{reason: string(noSessionReference)}
	case agentkind.FromRecord(ref.Agent) != start.Kind:
		return agentKindChanged
	default:
		return resumeSession(ref)
	}
}

func overrideResume(start staffing.MemberStart, override startrequest.ResumeOverride) resumeChoice {
	if override.ID == "" {
		return explicitFresh{}
	}
	if _, ok := harness.Lookup(start.Kind).Resume(); !ok {
		return agentKindDoesNotResume
	}
	return resumeSession{Agent: start.Kind.String(), Kind: "id", Value: override.ID}
}

func checkResumeChoice(ctx context.Context, in StartInput, start staffing.MemberStart, choice resumeChoice, prior []sessionlog.SessionID) MemberResume {
	result := MemberResume{Name: start.Name.String(), choice: choice}
	selected, resumes := choice.(resumeSession)
	_, blocked := choice.(resumeBlocked)
	if !resumes && !blocked {
		return result
	}

	resume, ok := harness.Lookup(start.Kind).Resume()
	if !ok {
		return result
	}
	alternatives, selectedFound, err := findResumeAlternatives(ctx, start, resume, prior, selected.Value, resumes)
	if resumes {
		check := checkedConversation(selected.Value, selectedFound, err)
		if check.Stored() {
			return result
		}
		reason := "up.resume.not_in_storage"
		if check.Storage() == staffing.ConversationReadFailed {
			reason = "up.resume.storage_unavailable"
		}
		result.choice = resumeBlocked{reason: reason, id: string(check.Ref())}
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
	var ids []string
	if checkSelected {
		ids = append(ids, selected)
	}
	for _, id := range prior {
		if agentkind.FromRecord(id.Agent) == start.Kind && id.Value != selected && !slices.Contains(ids, id.Value) {
			ids = append(ids, id.Value)
		}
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
		switch choice := member.choice.(type) {
		case resumeSession:
			resume, _ := harness.Lookup(agentkind.FromRecord(choice.Agent)).Resume() // Only supported kinds produce a resumeSession.
			plan.Members[i].Resume = &staffing.Resume{
				Args:         resume.Args(choice.Value),
				SessionKind:  choice.Kind,
				SessionValue: choice.Value,
			}
			canStart = true
		case explicitFresh:
			canStart = true
		case resumeBlocked:
			blocked = true
		}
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
