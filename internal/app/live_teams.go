package app

import (
	"context"
	"slices"

	"github.com/aq2bq/hergy/internal/domain/name"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"

	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"
)

func discoverInstances(ctx context.Context, wanted string) ([]staffingrex.Running, error) {
	read := discoverSession(ctx, wanted)
	return read.Runs, read.Err
}

func (r *Resolved) runState() (staffingfile.Reading, error) {
	store, err := staffingfile.Open()
	if err != nil {
		return staffingfile.Reading{}, err
	}
	state, exists, err := store.Read(r.ModelInstanceName())
	if err != nil {
		return state, err
	}
	if !exists || state.Generation() != r.generation {
		return state, staffingfile.ErrRunChanged
	}
	return state, nil
}

func currentInstanceHint(read session) name.Seen {
	pane := CurrentPane()
	if len(read.Runs) < 2 || pane == "" {
		return name.Seen{}
	}
	for _, run := range read.Runs {
		if slices.ContainsFunc(read.forRun(run.State).panes, func(p staffingrex.Pane) bool { return p.ID == pane }) {
			return run.Instance.Observation()
		}
	}
	return name.Seen{}
}
