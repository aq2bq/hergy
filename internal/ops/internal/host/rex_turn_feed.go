package host

import (
	"context"
	"slices"
	"strings"

	"github.com/aq2bq/hergy/internal/ops/internal/runningstate"
	"github.com/aq2bq/hergy/internal/ops/internal/terminal"
	"github.com/aq2bq/hergy/internal/recovery"
	"github.com/aq2bq/hergy/internal/staffing"
)

// RexTurnFeed observes the registered run in a single session.
type RexTurnFeed struct {
	team   *Rex
	reader *RexReader
}

// RexTurnSnapshot supplies the watcher’s placements and live members from one observation.
type RexTurnSnapshot struct {
	Tabs     []terminal.Tab
	Panes    []terminal.Pane
	Agents   []terminal.Agent
	Instance string
	Run      runningstate.State
	Recovery []recovery.Observation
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
	return f.current(ctx, false)
}

// CurrentWithRecovery includes process observations and the identity of the same connection.
func (f *RexTurnFeed) CurrentWithRecovery(ctx context.Context) (RexTurnSnapshot, <-chan struct{}, error) {
	return f.current(ctx, true)
}

func (f *RexTurnFeed) current(ctx context.Context, recoverable bool) (RexTurnSnapshot, <-chan struct{}, error) {
	type observation struct {
		snapshot RexTurnSnapshot
		next     <-chan struct{}
	}
	got, err := rexRead(ctx, f.reader, func(ctx context.Context, feed *rexFeed) (observation, error) {
		if recoverable && !feed.instanceRead {
			id, err := rexInstance(func(method string, in, out any) error { return feed.call(ctx, method, in, out) })
			if feed.failure != nil {
				return observation{}, feed.failure
			}
			feed.instance, feed.instanceRead = id, true
			if err != nil {
				return observation{}, err
			}
		}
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
		got := RexTurnSnapshot{Tabs: run.Tabs(), Panes: run.Panes(), Agents: agents}
		if recoverable {
			got.Instance, got.Run = feed.instance, state
			got.Recovery = feed.recoveryObservations(state)
		}
		return observation{got, feed.next}, err
	})
	return got.snapshot, got.next, err
}

// recoveryObservations reuses the process reads already made by the turn feed.
func (f *rexFeed) recoveryObservations(run runningstate.State) []recovery.Observation {
	var result []recovery.Observation
	launch := run.Staffing()
	for _, a := range run.RexAttempts() {
		if a.Kind.IsZero() {
			continue
		}
		o := recovery.Observation{Agent: staffing.AgentRef{Member: launch.Member(a.Label), ID: staffing.InvocationID(a.ID), Pane: staffing.PaneRef(a.BlockID)}}
		if a.BlockID != "" {
			if block := f.blocks[rexBlockKey{session: run.Launch().Workspace.ID, block: a.BlockID}]; block != nil && block.err == nil {
				o.Presence, o.Status = recoveryPresence(block.process), block.status.State
			}
		}
		result = append(result, o)
	}
	slices.SortFunc(result, func(a, b recovery.Observation) int {
		return strings.Compare(a.Member(), b.Member())
	})
	return result
}

func recoveryPresence(p rexProcess) recovery.Presence {
	switch {
	case p.exited():
		return recovery.Exited
	case p.shellCandidate():
		return recovery.Shell
	case p.Foreground.PID != 0:
		return recovery.Live
	default:
		return recovery.Unavailable
	}
}
