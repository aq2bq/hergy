package ops

import (
	"github.com/aq2bq/hergy/internal/definition"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/ops/internal/harness"
	"github.com/aq2bq/hergy/internal/ops/internal/sessionlog"
)

// MemberResume is a member's decision to resume a session or start fresh.
type MemberResume struct {
	Name   string
	choice resumeChoice
}

// Description describes the launch decision and why a member starts fresh.
func (m MemberResume) Description() string { return m.choice.description() }

type resumeChoice interface {
	description() string
}

type resumeSession sessionlog.SessionID

func (resumeSession) description() string { return i18n.T("up.resume.resume") }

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

func planResume(r *Resolved) ([]MemberResume, error) {
	log, err := openSessionLog()
	if err != nil {
		return nil, i18n.Errorf("up.resume.read_failed", err)
	}
	previous, err := log.LatestMemberSessions(r.ModelTeamName(), r.Project)
	if err != nil {
		return nil, i18n.Errorf("up.resume.read_failed", err)
	}
	plan := make([]MemberResume, len(r.Starts))
	for i, start := range r.Starts {
		plan[i] = MemberResume{Name: start.Name.String(), choice: chooseResume(start, previous)}
	}
	return plan, nil
}

func chooseResume(start definition.Start, previous map[string]sessionlog.SessionID) resumeChoice {
	ref, recorded := previous[start.Name.String()]
	switch {
	case !harness.SupportsResume(start.Kind):
		return agentKindDoesNotResume
	case !recorded:
		return noMemberRecord
	case ref.Value == "":
		return noSessionReference
	case ref.Agent != start.Kind:
		return agentKindChanged
	default:
		return resumeSession(ref)
	}
}

func prepareResume(in StartInput, plan *Plan) error {
	if !in.Resume {
		return nil
	}
	members, err := planResume(plan.Resolved)
	if err != nil {
		return err
	}
	plan.Resume = members
	count := 0
	for i, member := range members {
		if session, ok := member.choice.(resumeSession); ok {
			plan.Members[i].Resume = &definition.Resume{
				Args:         harness.ResumeArgs(session.Agent, session.Value),
				SessionKind:  session.Kind,
				SessionValue: session.Value,
			}
			count++
		}
	}
	if count > 0 {
		return nil
	}
	plan.Next = ""
	if in.Dry {
		return nil
	}
	emit(in.Observe, Event{Plan: plan})
	return refuse("invalid", i18n.Errorf("up.resume.none"))
}
