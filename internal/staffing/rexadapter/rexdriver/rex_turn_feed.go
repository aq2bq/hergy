package rexdriver

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/aq2bq/hergy/internal/rexclient"
	"github.com/aq2bq/hergy/internal/staffing"
	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
)

// RexTurnFeed observes the registered run in a single session.
type RexTurnFeed struct {
	team   *Rex
	reader *RexReader
}

// RexTurnSnapshot supplies the watcher’s placements and live members from one observation.
type RexTurnSnapshot struct {
	Tabs      []staffingrex.Tab
	Panes     []staffingrex.Pane
	Agents    []staffingrex.Agent
	Instance  string
	Run       staffingfile.Reading
	Processes []RexProcessReading
}

// RexProcessReading pairs a registered invocation with its cached process and status.
type RexProcessReading struct {
	Agent    staffing.AgentRef
	Process  rexclient.Process
	Status   rexclient.Status
	Observed bool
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

// AdvancePendingCleanups passes the observed launch to the Staffing cleanup driver.
func (f *RexTurnFeed) AdvancePendingCleanups(ctx context.Context, snapshot RexTurnSnapshot) ([]CleanupNotice, time.Time) {
	return f.team.AdvancePendingCleanups(ctx, snapshot.Run)
}

// Current returns one observation and a notification for the next change or disconnect.
func (f *RexTurnFeed) Current(ctx context.Context) (RexTurnSnapshot, <-chan struct{}, error) {
	return f.current(ctx, false)
}

// CurrentWithProcesses includes process observations and the identity of the same connection.
func (f *RexTurnFeed) CurrentWithProcesses(ctx context.Context) (RexTurnSnapshot, <-chan struct{}, error) {
	return f.current(ctx, true)
}

func (f *RexTurnFeed) current(ctx context.Context, withProcesses bool) (RexTurnSnapshot, <-chan struct{}, error) {
	type observation struct {
		snapshot RexTurnSnapshot
		next     <-chan struct{}
	}
	got, err := rexRead(ctx, f.reader, func(ctx context.Context, feed *rexFeed) (observation, error) {
		if withProcesses && !feed.instanceRead {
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
		runs := []staffingfile.Reading{state}
		feed.track(runs)
		if withProcesses {
			feed.cleanupBlocks = make(map[rexBlockKey]bool)
			for _, cleanup := range state.Staffing().PendingCleanups() {
				key := rexBlockKey{session: f.team.session.String(), block: string(cleanup.Previous.Pane)}
				feed.cleanupBlocks[key] = true
			}
		}
		if err := feed.settle(ctx, runs); err != nil {
			return observation{}, err
		}
		snapshot := feed.snapshot(runs)
		run := snapshot.layout.runs[0]
		agents, err := snapshot.Agents(run)
		got := RexTurnSnapshot{Tabs: run.Tabs(), Panes: run.Panes(), Agents: agents}
		if withProcesses {
			got.Instance, got.Run = feed.instance, state
			got.Processes = feed.processReadings(state)
		}
		return observation{got, feed.next}, err
	})
	return got.snapshot, got.next, err
}

// processReadings reuses the process reads already made by the turn feed.
func (f *rexFeed) processReadings(run staffingfile.Reading) []RexProcessReading {
	var result []RexProcessReading
	launch := run.Staffing()
	for _, a := range run.RexAttempts() {
		if a.Kind.IsZero() {
			continue
		}
		o := RexProcessReading{Agent: staffing.AgentRef{Member: launch.Member(a.Label), ID: staffing.InvocationID(a.ID), Pane: staffing.PaneRef(a.BlockID)}}
		if a.BlockID != "" {
			if block := f.blocks[rexBlockKey{session: run.Launch().Workspace.ID, block: a.BlockID}]; block != nil && block.err == nil {
				o.Process, o.Status, o.Observed = rexclient.Process(block.process), rexclient.ParseStatus(block.status.State), true
			}
		}
		result = append(result, o)
	}
	slices.SortFunc(result, func(a, b RexProcessReading) int {
		return strings.Compare(a.Agent.Member.Name, b.Agent.Member.Name)
	})
	return result
}
