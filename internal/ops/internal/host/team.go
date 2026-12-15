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
)

// Start ties the driver to the backend that Begin will persist.
type Start struct {
	driver terminal.Driver
}

func OnHerdr(h *herdr.Herdr) Start {
	return Start{driver: h}
}

func OnRex(ctx context.Context, block name.PaneID) Start {
	return Start{driver: &rex{ctx: ctx, caller: block}}
}

func (s Start) Driver() terminal.Driver { return s.driver }

func (s Start) Begin(store runningstate.Store, team name.TeamName, facts runningstate.Launch) (runningstate.Generation, error) {
	if s.driver == nil {
		return runningstate.Generation{}, ErrUnbound
	}
	r, direct := s.driver.(*rex)
	facts.Backend = runningstate.Herdr()
	if direct {
		if r.caller == "" || facts.Workspace.ID == "" {
			return runningstate.Generation{}, ErrUnbound
		}
		facts.Backend = runningstate.Rex()
	}
	gen, err := store.Begin(team, facts)
	if direct && err == nil {
		r.bind(team, gen, facts.Workspace.ID)
	}
	return gen, err
}

// Team is a binding for an existing run. Only Open constructs the two
// implementations. A run is never selected by the caller's environment.
type Team interface {
	Driver() terminal.Driver
	State() runningstate.State
	bound()
}

type HerdrTeam struct {
	state  runningstate.State
	driver *herdr.Herdr
}

func (t *HerdrTeam) Driver() terminal.Driver   { return t.driver }
func (t *HerdrTeam) State() runningstate.State { return t.state }
func (*HerdrTeam) bound()                      {}

// RexTeam is deliberately unavailable on a bare Rex connection. The private
// implementation owns the generation and session; neither is a call argument.
type RexTeam interface {
	Team
	ChosenResume(member name.HerdrName) (ResumeChoice, error)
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
func (*rexTeam) ChosenResume(name.HerdrName) (ResumeChoice, error) {
	panic("todo: check membership and read program_resume_records")
}

var _ RexTeam = (*rexTeam)(nil)

var ErrUnbound = errors.New("terminal: missing launch identity")

// Open requires a store reading. The Herdr factory is lazy: an operation on
// Rex need not find an installed Herdr or inspect its server.
func Open(ctx context.Context, state runningstate.State, newHerdr func() *herdr.Herdr) (Team, error) {
	if state.Generation().String() == "" || state.Name().String() == "" {
		return nil, ErrUnbound
	}
	launch := state.Launch()
	if launch.Backend == runningstate.Rex() {
		if launch.Workspace.ID == "" {
			return nil, ErrUnbound
		}
		driver := &rex{ctx: ctx}
		driver.bind(state.Name(), state.Generation(), launch.Workspace.ID)
		return &rexTeam{state: state, driver: driver}, nil
	}
	return &HerdrTeam{state: state, driver: newHerdr()}, nil
}
