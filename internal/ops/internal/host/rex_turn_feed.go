package host

import (
	"context"

	"github.com/aq2bq/hergy/internal/ops/internal/runningstate"
	"github.com/aq2bq/hergy/internal/ops/internal/terminal"
)

type RexTurnFeed struct {
	team   *Rex
	reader *RexReader
}

type RexTurnSnapshot struct {
	Tabs   []terminal.Tab
	Panes  []terminal.Pane
	Agents []terminal.Agent
}

func (r *Rex) TurnFeed(ctx context.Context, endpoint string) (*RexTurnFeed, error) {
	reader, ready := newRexReader(ctx, r.store, rexReadSource{endpoint: endpoint, session: r.session})
	if err := <-ready; err != nil {
		reader.Close()
		return nil, err
	}
	return &RexTurnFeed{team: r, reader: reader}, nil
}

func (f *RexTurnFeed) Close() { f.reader.Close() }

func (f *RexTurnFeed) Current(ctx context.Context) (RexTurnSnapshot, <-chan struct{}, error) {
	state, err := f.team.current()
	if err != nil {
		return RexTurnSnapshot{}, nil, err
	}
	type observation struct {
		snapshot RexTurnSnapshot
		next     <-chan struct{}
	}
	got, err := rexRead(ctx, f.reader, func(ctx context.Context, feed *rexFeed) (observation, error) {
		runs := []runningstate.State{state}
		feed.track(runs)
		if err := feed.settle(ctx, runs); err != nil {
			return observation{}, err
		}
		snapshot := feed.snapshot(runs)
		run := snapshot.layout.runs[0]
		agents, err := snapshot.Agents(run)
		return observation{RexTurnSnapshot{Tabs: run.Tabs(), Panes: run.Panes(), Agents: agents}, feed.next}, err
	})
	return got.snapshot, got.next, err
}
