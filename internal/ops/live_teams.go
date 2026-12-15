package ops

import (
	"context"
	"errors"
	"slices"

	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/ops/internal/host"
	"github.com/aq2bq/hergy/internal/ops/internal/runningstate"
	"github.com/aq2bq/hergy/internal/ops/internal/team"
)

// discoverTeams starts from registrations. Reads that failed cannot prove a
// team is absent, or match a tab from a different group.
func discoverTeams(ctx context.Context, port Port, wanted string) ([]team.Running, error) {
	return discoverTeamsWithHerdr(ctx, wanted, func() session { return readSession(port) })
}

// discoverTeamsWithHerdr shares the registration join with callers that already
// hold a herdr snapshot for the rest of their answer.
func discoverTeamsWithHerdr(ctx context.Context, wanted string, readHerdr func() session) ([]team.Running, error) {
	store, err := runningstate.Open()
	if err != nil {
		return nil, err
	}
	var states []runningstate.State
	if explicit, parseErr := name.ParseTeamName(wanted); parseErr == nil {
		state, exists, err := store.Read(explicit)
		if err != nil {
			return nil, err
		}
		if exists {
			states = []runningstate.State{state}
		}
	} else {
		states, err = store.List()
		if err != nil {
			return nil, err
		}
	}
	var herdrStates []runningstate.State
	rexStates := make(map[string][]runningstate.State)
	for _, state := range states {
		launch := state.Launch()
		if launch.Backend == runningstate.Rex() {
			rexStates[launch.Workspace.ID] = append(rexStates[launch.Workspace.ID], state)
		} else {
			herdrStates = append(herdrStates, state)
		}
	}
	var found []team.Running
	var unavailable []error
	if len(herdrStates) > 0 || len(rexStates) == 0 {
		read := readHerdr()
		if read.Err != nil {
			unavailable = append(unavailable, read.Err)
		}
		found = append(found, team.RunningTeams(read.Tabs, herdrStates)...)
	}
	for _, group := range rexStates {
		tabs, err := host.RexTabs(ctx, group)
		if err != nil {
			unavailable = append(unavailable, err)
			continue
		}
		found = append(found, team.RunningOn(teamTabs(tabs, nil, nil), group, runningstate.Rex())...)
	}
	if len(found) == 0 {
		return nil, errors.Join(unavailable...)
	}
	return found, nil
}

func runRead(ctx context.Context, state runningstate.State, port Port) session {
	if state.Launch().Backend != runningstate.Rex() {
		return readSession(port)
	}
	bound, err := terminalForRun(ctx, state, port)
	if err != nil {
		return session{Err: err}
	}
	return readInventory(bound.Driver())
}

func (r *Resolved) runState() (runningstate.State, error) {
	store, err := runningstate.Open()
	if err != nil {
		return runningstate.State{}, err
	}
	state, exists, err := store.Read(r.ModelTeamName())
	if err != nil {
		return state, err
	}
	if !exists || state.Generation() != r.generation {
		return state, runningstate.ErrRunChanged
	}
	return state, nil
}

func currentTeamHint(ctx context.Context, runs []team.Running, port Port) name.Seen {
	if len(runs) < 2 {
		return name.Seen{}
	}
	if pane := currentRexPane(); pane != "" {
		for _, run := range runs {
			if run.State.Launch().Backend != runningstate.Rex() {
				continue
			}
			if !slices.ContainsFunc(run.State.RexAttempts(), func(a runningstate.RexAttempt) bool { return a.BlockID == pane.String() }) {
				continue
			}
			bound, err := terminalForRun(ctx, run.State, port)
			if err != nil {
				return name.Seen{}
			}
			if found, err := bound.Driver().FindPane(pane); err == nil && found == pane {
				return run.Team.Observation()
			}
		}
		return name.Seen{}
	}
	if pane := CurrentPane(); pane != "" {
		agent, err := herdrTerminal(ctx, port).Agent(pane)
		if err == nil {
			return teamOfAgent(slices.DeleteFunc(slices.Clone(runs), func(run team.Running) bool {
				return run.State.Launch().Backend == runningstate.Rex()
			}), agent.Name)
		}
	}
	return name.Seen{}
}

func selfPane(state runningstate.State) name.PaneID {
	if state.Launch().Backend == runningstate.Rex() {
		return currentRexPane()
	}
	return CurrentPane()
}

func memberSelf(r *Resolved) name.PaneID {
	state, _ := r.runState()
	return selfPane(state)
}

func terminalBackend(state runningstate.State) string {
	if state.Launch().Backend == runningstate.Rex() {
		return "rex"
	}
	return "herdr"
}
