// Package host binds one terminal to a team. A driver prepared for up
// has no run identity, so it cannot expose any Rex-only operations.
package host

import (
	"context"
	"errors"

	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/ops/internal/herdr"
	"github.com/aq2bq/hergy/internal/ops/internal/runningstate"
	"github.com/aq2bq/hergy/internal/ops/internal/terminal"
	"github.com/aq2bq/hergy/internal/ops/internal/terminal/rexid"
)

// Start ties the driver to the backend that Begin will persist.
type Start struct {
	driver terminal.Driver
}

// OnHerdr prepares herdr reads for a launch.
func OnHerdr(h *herdr.Herdr) Start {
	return Start{driver: h}
}

// OnRex binds a launch only when the named block owns the caller's PTY.
func OnRex(ctx context.Context, raw string, sessionLeader int) (Start, error) {
	block, err := rexid.ParseBlock(raw)
	if err != nil {
		return Start{}, err
	}
	r := &rex{ctx: ctx, caller: block}
	if _, err := r.CurrentWorkspace(); err != nil {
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

// bootReads hides the dynamic driver as well as the mutating method set.
type bootReads struct{ terminal.BootReads }

// Reads exposes only preflight observations.
func (s Start) Reads() terminal.BootReads { return bootReads{s.driver} }

// IsRex reports whether the caller selected Rex.
func (s Start) IsRex() bool { _, direct := s.driver.(*rex); return direct }

// Begin reserves the team and returns the driver bound to that generation.
func (s Start) Begin(store runningstate.Store, team name.TeamName, facts runningstate.Launch, previous runningstate.Generation) (terminal.Driver, runningstate.Generation, error) {
	if s.driver == nil {
		return nil, runningstate.Generation{}, ErrUnbound
	}
	facts.Backend = runningstate.Herdr()
	driver := s.driver
	if r, direct := s.driver.(*rex); direct {
		session, err := rexid.ParseSession(facts.Workspace.ID)
		if err != nil {
			return nil, runningstate.Generation{}, err
		}
		facts.Backend = runningstate.Rex()
		bound := *r
		bound.session = session
		driver = &bound
	}
	gen, err := store.Reserve(team, facts, previous)
	if err != nil {
		return nil, runningstate.Generation{}, err
	}
	if r, direct := driver.(*rex); direct {
		r.bind(team, gen, r.session, store)
	}
	return driver, gen, nil
}

// Team is a binding for an existing run. Only Open constructs the two
// implementations. A run is never selected by the caller's environment.
type Team interface {
	Driver() terminal.Driver
	State() runningstate.State
	bound()
}

// HerdrTeam is a registered herdr run.
type HerdrTeam struct {
	state  runningstate.State
	driver *herdr.Herdr
}

// Driver returns the terminal operations for the run.
func (t *HerdrTeam) Driver() terminal.Driver { return t.driver }

// State returns the registration used to open the run.
func (t *HerdrTeam) State() runningstate.State { return t.state }
func (*HerdrTeam) bound()                      {}

// RexTeam is deliberately unavailable on a bare Rex connection. The private
// implementation owns the generation and session; neither is a call argument.
type RexTeam interface {
	Team
	ChosenResume(member name.HerdrName) (ResumeChoice, error)
	TurnFeed(context.Context, string) (*RexTurnFeed, error)
	onRex()
}

// ResumeChoice excludes the command and environment, which can contain secrets.
type ResumeChoice struct {
	Chosen, Trusted bool
}

type rexTeam struct {
	state  runningstate.State
	driver *rex
}

func (t *rexTeam) Driver() terminal.Driver   { return t.driver }
func (t *rexTeam) State() runningstate.State { return t.state }
func (*rexTeam) bound()                      {}
func (*rexTeam) onRex()                      {}
func (t *rexTeam) ChosenResume(member name.HerdrName) (ResumeChoice, error) {
	a, err := t.driver.placement(member)
	if err != nil {
		return ResumeChoice{}, err
	}
	if a.Kind == "" {
		return ResumeChoice{}, ErrUnbound
	}
	block, err := rexid.ParseBlock(a.BlockID)
	if err != nil {
		return ResumeChoice{}, err
	}
	result, err := rexBlockRead[struct{ Records []ResumeChoice }](t.driver, block, "program_resume_records")
	if err != nil {
		return ResumeChoice{}, err
	}
	for _, record := range result.Records {
		if record.Chosen {
			return record, nil
		}
	}
	return ResumeChoice{}, nil
}

var _ RexTeam = (*rexTeam)(nil)

// ErrUnbound means no verified block, session or run was selected.
var ErrUnbound = errors.New("terminal: missing launch identity")

// Open requires a store reading. The Herdr factory is lazy: an operation on
// Rex need not find an installed Herdr or inspect its server.
func Open(ctx context.Context, state runningstate.State, newHerdr func() *herdr.Herdr) (Team, error) {
	if state.Generation().String() == "" || state.Name().String() == "" {
		return nil, ErrUnbound
	}
	launch := state.Launch()
	if launch.Backend == runningstate.Rex() {
		session, err := rexid.ParseSession(launch.Workspace.ID)
		if err != nil {
			return nil, err
		}
		store, err := runningstate.Open()
		if err != nil {
			return nil, err
		}
		driver := &rex{ctx: ctx}
		driver.bind(state.Name(), state.Generation(), session, store)
		return &rexTeam{state: state, driver: driver}, nil
	}
	return &HerdrTeam{state: state, driver: newHerdr()}, nil
}
