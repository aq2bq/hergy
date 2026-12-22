package ops

import (
	"context"
	"slices"

	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/ops/internal/runningstate"
	"github.com/aq2bq/hergy/internal/ops/internal/team"
	"github.com/aq2bq/hergy/internal/ops/internal/terminal"
)

func discoverTeams(ctx context.Context, wanted string) ([]team.Running, error) {
	read := discoverSession(ctx, wanted)
	return read.Runs, read.Err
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

func currentTeamHint(read session) name.Seen {
	pane := CurrentPane()
	if len(read.Runs) < 2 || pane == "" {
		return name.Seen{}
	}
	for _, run := range read.Runs {
		if slices.ContainsFunc(read.forRun(run.State).panes, func(p terminal.Pane) bool { return p.ID == pane }) {
			return run.Team.Observation()
		}
	}
	return name.Seen{}
}
