package ops

import (
	"os"

	"github.com/aq2bq/hergy/internal/activity"

	"github.com/aq2bq/hergy/internal/ops/internal/herdr"
	"github.com/aq2bq/hergy/internal/ops/internal/herdrcli"
	"github.com/aq2bq/hergy/internal/ops/internal/protocol"
	"github.com/aq2bq/hergy/internal/ops/internal/runningstate"
	"github.com/aq2bq/hergy/internal/ops/internal/team"
	"github.com/aq2bq/hergy/internal/ops/internal/terminal"
)

// Port is the transport supplied by an entry point or a deterministic test.
type Port interface {
	Verify(string) error
	JSON(...string) (map[string]any, error)
	Text(...string) (string, error)
}

func portOrDefault(port Port) Port {
	if port != nil {
		return port
	}
	return herdrcli.New(os.Getenv("HERGY_HERDR"))
}

// session is one herdr reading used by operation preconditions.
type session struct {
	Runs       []team.Running
	Rex        map[string]session
	Seen       map[string]activity.Watch
	Tabs       []team.Tab
	Agents     []protocol.Agent
	Workspaces []herdr.Workspace
	AgentsRead bool
	Err        error
}

// forRun returns only the inventory that can establish membership of this run.
func (s session) forRun(run runningstate.State) session {
	if run.Launch().Backend == runningstate.Rex() {
		return s.Rex[run.Name().String()]
	}
	return s
}

// readSession reads current state, without a screen cache or project filter.
func readSession(port Port) session {
	port = portOrDefault(port)
	if p, ok := port.(interface {
		SessionSnapshot() (herdr.SessionSnapshot, error)
	}); ok {
		snap, err := p.SessionSnapshot()
		return session{Tabs: teamTabs(snap.Tabs, snap.Agents, snap.Panes), Agents: snap.Agents, Workspaces: snap.Workspaces, AgentsRead: true, Err: err}
	}
	return readInventory(herdr.New(port))
}

func readInventory(h terminal.Inventory) session {
	tabs, err := h.Tabs()
	if err != nil {
		return session{Err: err}
	}
	panes, _ := h.Panes()
	agents, agentErr := h.LiveAgents()
	return session{Tabs: teamTabs(tabs, agents, panes), Agents: agents, AgentsRead: agentErr == nil}
}
