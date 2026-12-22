package host

import (
	"context"

	"github.com/aq2bq/hergy/internal/ops/internal/runningstate"
	"github.com/aq2bq/hergy/internal/ops/internal/terminal"
)

// RexTurnFeed observes the registered run in a single session.
type RexTurnFeed struct {
	team   *Rex
	reader *RexReader
}

// RexTurnSnapshot supplies the watcher’s placements and live members from one observation.
type RexTurnSnapshot struct {
	Tabs   []terminal.Tab
	Panes  []terminal.Pane
	Agents []terminal.Agent
}

// TurnFeed opens the subscription for this run’s session.
func (r *Rex) TurnFeed(ctx context.Context, endpoint string) (*RexTurnFeed, error) {
	reader, ready := newRexReader(ctx, r.store, rexReadSource{endpoint: endpoint, session: r.session})
	if err := <-ready; err != nil {
		reader.Close()
		return nil, err
	}
	return &RexTurnFeed{team: r, reader: reader}, nil
}

// Close ends the turn subscription.
func (f *RexTurnFeed) Close() { f.reader.Close() }

// Current returns one observation and a notification for the next change or disconnect.
func (f *RexTurnFeed) Current(ctx context.Context) (RexTurnSnapshot, <-chan struct{}, error) {
	type observation struct {
		snapshot RexTurnSnapshot
		next     <-chan struct{}
	}
	got, err := rexRead(ctx, f.reader, func(ctx context.Context, feed *rexFeed) (observation, error) {
		state, err := f.team.current()
		if err != nil {
			return observation{}, err
		}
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
