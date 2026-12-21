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
func discoverTeams(ctx context.Context, wanted string) ([]team.Running, error) {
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
	rexStates := make(map[string][]runningstate.State)
	for _, state := range states {
		id := state.Launch().Workspace.ID
		rexStates[id] = append(rexStates[id], state)
	}
	var found []team.Running
	var unavailable []error
	for _, group := range rexStates {
		tabs, err := host.RexTabs(ctx, group)
		if err != nil {
			unavailable = append(unavailable, err)
			continue
		}
		found = append(found, team.RunningTeams(teamTabs(tabs, nil, nil), group)...)
	}
	if len(found) == 0 {
		return nil, errors.Join(unavailable...)
	}
	return found, nil
}

func runRead(ctx context.Context, state runningstate.State) session {
	bound, err := host.Open(ctx, state)
	if err != nil {
		return session{Err: err}
	}
	return readInventory(bound)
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

func currentTeamHint(ctx context.Context, runs []team.Running) name.Seen {
	pane := CurrentPane()
	if len(runs) < 2 || pane == "" {
		return name.Seen{}
	}
	for _, run := range runs {
		if !slices.ContainsFunc(run.State.RexAttempts(), func(a runningstate.RexAttempt) bool { return a.BlockID == pane.String() }) {
			continue
		}
		bound, err := host.Open(ctx, run.State)
		if err != nil {
			return name.Seen{}
		}
		if found, err := bound.FindPane(pane); err == nil && found == pane {
			return run.Team.Observation()
		}
	}
	return name.Seen{}
}
