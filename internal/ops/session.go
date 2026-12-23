package ops

import (
	"context"
	"errors"
	"slices"

	"github.com/aq2bq/hergy/internal/domain/name"

	"github.com/aq2bq/hergy/internal/activity"
	"github.com/aq2bq/hergy/internal/ops/internal/host"
	"github.com/aq2bq/hergy/internal/ops/internal/runningstate"
	"github.com/aq2bq/hergy/internal/ops/internal/screenlog"
	"github.com/aq2bq/hergy/internal/ops/internal/team"
	"github.com/aq2bq/hergy/internal/ops/internal/terminal"
	"github.com/aq2bq/hergy/internal/ops/internal/turns"
)

// session holds the observed runs and the inventory scoped to each one.
type session struct {
	Runs       []team.Running
	ByTeam     map[string]session
	Seen       map[string]activity.Watch
	Tabs       []team.Tab
	Agents     []terminal.Agent
	Workspaces []terminal.Workspace
	AgentsRead bool
	watching   bool
	Err        error
	targets    map[string]host.ScreenTarget
	panes      []terminal.Pane
	state      runningstate.State
}

func (s session) forRun(run runningstate.State) session { return s.ByTeam[run.Name().String()] }

func readSession(ctx context.Context) session {
	return readNamedSession(ctx, "")
}

func readNamedSession(ctx context.Context, wanted string) session {
	reader, err := openRex(ctx)
	if err != nil {
		return session{Err: err}
	}
	defer reader.Close()
	return observeSession(ctx, reader, wanted)
}

func observeSession(ctx context.Context, reader *host.RexReader, wanted string) session {
	var snapshot host.Snapshot
	var err error
	if explicit, parseErr := name.ParseTeamName(wanted); parseErr == nil {
		snapshot, err = reader.Team(ctx, explicit)
	} else {
		snapshot, err = reader.All(ctx)
	}
	if err != nil {
		return session{Err: err}
	}
	return snapshotSession(snapshot)
}

func discoverSession(ctx context.Context, wanted string) session {
	reader, err := openRex(ctx)
	if err != nil {
		return session{Err: err}
	}
	defer reader.Close()
	var layout host.Layout
	if explicit, parseErr := name.ParseTeamName(wanted); parseErr == nil {
		layout, err = reader.TeamLayout(ctx, explicit)
	} else {
		layout, err = reader.Layout(ctx)
	}
	if err != nil {
		return session{Err: err}
	}
	return layoutSession(layout)
}

func layoutSession(layout host.Layout) session {
	read := session{Workspaces: layout.Workspaces(), ByTeam: make(map[string]session)}
	for _, run := range layout.Runs() {
		state := run.State()
		if err := run.Err(); err != nil {
			read.ByTeam[state.Name().String()] = session{Err: err, state: state}
			read.Err = errors.Join(read.Err, err)
			continue
		}
		tabs := teamTabs(run.Tabs(), nil, run.Panes())
		read.Runs = append(read.Runs, team.RunningTeams(tabs, []runningstate.State{state})...)
		read.ByTeam[state.Name().String()] = session{Tabs: tabs, panes: run.Panes(), state: state}
	}
	if len(read.Runs) > 0 {
		read.Err = nil
	}
	return read
}

func snapshotSession(snapshot host.Snapshot) session {
	read := layoutSession(snapshot.Layout())
	stateDir, dirErr := screenlog.DefaultDir()
	for _, run := range snapshot.Layout().Runs() {
		state := run.State()
		agents, err := snapshot.Agents(run)
		watching := run.Watching() || dirErr == nil && turns.Watching(stateDir, state.Name())
		inventory := session{Tabs: teamTabs(run.Tabs(), agents, run.Panes()), Agents: agents, AgentsRead: err == nil, Err: err, state: state, panes: run.Panes(),
			watching: watching, Seen: make(map[string]activity.Watch, len(agents)), targets: make(map[string]host.ScreenTarget)}
		for _, agent := range agents {
			if !agent.StatusAt.IsZero() {
				inventory.Seen[agent.Name.String()] = activity.Watch{At: agent.StatusAt}
			}
			if target, ok := snapshot.Target(run, agent.Name); ok {
				inventory.targets[agent.Name.String()] = target
			}
		}
		read.ByTeam[state.Name().String()] = inventory
	}
	var unread error
	read.Runs = slices.DeleteFunc(read.Runs, func(run team.Running) bool {
		err := read.forRun(run.State).Err
		unread = errors.Join(unread, err)
		return err != nil
	})
	if len(read.Runs) == 0 {
		read.Err = errors.Join(read.Err, unread)
	}
	return read
}

func (r *Reader) readLayout(ctx context.Context) session {
	reader, release, err := r.rexReader(ctx)
	if err != nil {
		return session{Err: err}
	}
	defer release()
	layout, err := reader.Layout(ctx)
	if err != nil {
		return session{Err: err}
	}
	return layoutSession(layout)
}
