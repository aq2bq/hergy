package ops

import (
	"context"

	"github.com/aq2bq/hergy/internal/activity"
	"github.com/aq2bq/hergy/internal/ops/internal/host"
	"github.com/aq2bq/hergy/internal/ops/internal/runningstate"
	"github.com/aq2bq/hergy/internal/ops/internal/team"
	"github.com/aq2bq/hergy/internal/ops/internal/terminal"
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
	Err        error
	targets    map[string]host.ScreenTarget
}

func (s session) forRun(run runningstate.State) session { return s.ByTeam[run.Name().String()] }

func readSession(ctx context.Context) session {
	spaces, err := host.Sessions(ctx)
	if err != nil {
		return session{Err: err}
	}
	runs, err := discoverTeams(ctx, "")
	if err != nil {
		return session{Workspaces: spaces, Err: err}
	}
	read := session{Workspaces: spaces, ByTeam: make(map[string]session, len(runs))}
	for _, run := range runs {
		inventory := runRead(ctx, run.State)
		if inventory.Err != nil || len(inventory.Tabs) == 0 {
			continue
		}
		inventory.Seen = make(map[string]activity.Watch, len(inventory.Agents))
		for _, agent := range inventory.Agents {
			if !agent.StatusAt.IsZero() {
				inventory.Seen[agent.Name.String()] = activity.Watch{At: agent.StatusAt}
			}
		}
		read.ByTeam[run.Team.String()] = inventory
		read.Runs = append(read.Runs, run)
	}
	return read
}

func readInventory(h *host.Rex) session {
	tabs, err := h.Tabs()
	if err != nil {
		return session{Err: err}
	}
	panes, _ := h.Panes()
	agents, agentErr := h.LiveAgents()
	return session{Tabs: teamTabs(tabs, agents, panes), Agents: agents, AgentsRead: agentErr == nil}
}

func layoutSession(layout host.Layout) session {
	read := session{Workspaces: layout.Workspaces(), ByTeam: make(map[string]session)}
	for _, run := range layout.Runs() {
		if run.Err() != nil {
			continue
		}
		state := run.State()
		tabs := teamTabs(run.Tabs(), nil, run.Panes())
		read.Runs = append(read.Runs, team.RunningTeams(tabs, []runningstate.State{state})...)
		read.ByTeam[state.Name().String()] = session{Tabs: tabs}
	}
	return read
}

func snapshotSession(snapshot host.Snapshot) session {
	read := layoutSession(snapshot.Layout())
	for _, run := range snapshot.Layout().Runs() {
		state := run.State()
		agents, err := snapshot.Agents(run)
		inventory := session{Tabs: teamTabs(run.Tabs(), agents, run.Panes()), Agents: agents, AgentsRead: err == nil, Err: err,
			Seen: make(map[string]activity.Watch, len(agents)), targets: make(map[string]host.ScreenTarget)}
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
	return read
}

func (r *Reader) readLayout(ctx context.Context) session {
	reader, close, err := r.rexReader(ctx)
	if err != nil {
		return session{Err: err}
	}
	defer close()
	layout, err := reader.Layout(ctx)
	if err != nil {
		return session{Err: err}
	}
	return layoutSession(layout)
}
