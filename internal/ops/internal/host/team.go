package host

import (
	"context"
	"errors"

	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/ops/internal/harness"
	"github.com/aq2bq/hergy/internal/ops/internal/runningstate"
	"github.com/aq2bq/hergy/internal/ops/internal/terminal/rexid"
)

// Start selects the Rex session for a launch. Begin binds its new team.
type Start struct{ driver *Rex }

// OnRex binds a launch only when the named block owns the caller's PTY.
func OnRex(ctx context.Context, raw string, sessionLeader int) (Start, error) {
	block, err := rexid.ParseBlock(raw)
	if err != nil {
		return Start{}, err
	}
	r := &Rex{ctx: ctx, caller: block}
	if _, err := r.resolveCallerSession(); err != nil {
		return Start{}, err
	}
	process, err := r.process(block)
	if err != nil {
		return Start{}, err
	}
	if sessionLeader <= 0 || process.Child.PID != sessionLeader || process.LastExit != nil {
		return Start{}, ErrUnbound
	}
	return Start{driver: r}, nil
}

// InSession selects a session by its full ID for an HQ launch.
func InSession(ctx context.Context, id string) (Start, error) {
	session, err := rexid.ParseSession(id)
	if err != nil {
		return Start{}, err
	}
	return Start{driver: &Rex{ctx: ctx, session: session}}, nil
}

// SessionID returns the verified session selected for the launch.
func (s Start) SessionID() string { return s.driver.SessionID() }

// SessionID returns the verified session for this run.
func (r *Rex) SessionID() string { return r.session.String() }

// Begin reserves the team and returns Rex bound to that generation.
func (s Start) Begin(store runningstate.Store, team name.TeamName, facts runningstate.Launch, previous runningstate.Generation) (*Rex, runningstate.Generation, error) {
	if s.driver == nil || s.driver.session.String() != facts.Workspace.ID {
		return nil, runningstate.Generation{}, ErrUnbound
	}
	gen, err := store.Reserve(team, facts, previous)
	if err != nil {
		return nil, runningstate.Generation{}, err
	}
	bound := *s.driver
	bound.bind(team, gen, bound.session, store)
	return &bound, gen, nil
}

// ResumeChoice excludes the command and environment, which can contain secrets.
type ResumeChoice struct {
	Chosen, Trusted bool
	Session         string
}

// ChosenResume reads the resume record for this run's member.
func (r *Rex) ChosenResume(member name.AgentName) (ResumeChoice, error) {
	a, err := r.placement(member)
	if err != nil {
		return ResumeChoice{}, err
	}
	if a.Kind.IsZero() {
		return ResumeChoice{}, ErrUnbound
	}
	block, err := rexid.ParseBlock(a.BlockID)
	if err != nil {
		return ResumeChoice{}, err
	}
	type record struct {
		Chosen, Trusted bool
		Command         []string
	}
	result, err := rexBlockRead[struct{ Records []record }](r, block, "program_resume_records")
	if err != nil {
		return ResumeChoice{}, err
	}
	for _, record := range result.Records {
		if record.Chosen {
			return ResumeChoice{Chosen: true, Trusted: record.Trusted, Session: harness.Lookup(a.Kind).ReportedSession(record.Command)}, nil
		}
	}
	return ResumeChoice{}, nil
}

// ErrUnbound means no verified block, session or run was selected.
var ErrUnbound = errors.New("terminal: missing launch identity")

// Open binds operations to the session in a run registration.
func Open(ctx context.Context, state runningstate.State) (*Rex, error) {
	if state.Generation().String() == "" || state.Name().String() == "" {
		return nil, ErrUnbound
	}
	session, err := rexid.ParseSession(state.Launch().Workspace.ID)
	if err != nil {
		return nil, err
	}
	store, err := runningstate.Open()
	if err != nil {
		return nil, err
	}
	driver := &Rex{ctx: ctx}
	driver.bind(state.Name(), state.Generation(), session, store)
	return driver, nil
}
