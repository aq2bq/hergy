package app

import (
	"context"
	"errors"
	"maps"
	"slices"

	"github.com/aq2bq/hergy/internal/domain/name"

	"github.com/aq2bq/hergy/internal/activity"
	"github.com/aq2bq/hergy/internal/display"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter/rexdriver"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"

	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"

	turnfile "github.com/aq2bq/hergy/internal/turntaking/statefile"

	"github.com/aq2bq/hergy/internal/statefile"
)

// session holds the observed runs and the inventory scoped to each one.
type session struct {
	Runs       []staffingrex.Running
	ByInstance map[string]session
	Seen       map[string]activity.Watch
	Tabs       []staffingrex.InstanceTab
	Agents     []staffingrex.Agent
	Workspaces []staffingrex.Workspace
	AgentsRead bool
	watching   bool
	Err        error
	targets    map[string]rexdriver.ScreenTarget
	panes      []staffingrex.Pane
	locations  map[staffing.PaneRef]staffingrex.PaneLocation
	state      staffingfile.Reading
}

func (s session) forRun(run staffingfile.Reading) session { return s.ByInstance[run.Name().String()] }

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

func observeSession(ctx context.Context, reader *rexdriver.RexReader, wanted string) session {
	var snapshot rexdriver.Snapshot
	var err error
	if explicit, parseErr := name.ParseInstanceName(wanted); parseErr == nil {
		snapshot, err = reader.Instance(ctx, explicit)
	} else {
		snapshot, err = reader.All(ctx)
	}
	if err != nil {
		return session{Err: err}
	}
	return snapshotSession(snapshot)
}

func readLocatedSession(ctx context.Context, wanted string) session {
	reader, err := openRex(ctx)
	if err != nil {
		return session{Err: err}
	}
	defer reader.Close()
	return observeLocatedSession(ctx, reader, wanted, false)
}

// observeLocatedSession keeps agent observations scoped to their registered
// session and separately locates the launch's owned blocks across the server.
func observeLocatedSession(ctx context.Context, reader *rexdriver.RexReader, wanted string, requireLocations bool) session {
	read := observeSession(ctx, reader, wanted)
	if read.Err != nil && len(read.ByInstance) == 0 {
		return read
	}
	read.Runs = nil
	var unread error
	for _, teamInstance := range slices.Sorted(maps.Keys(read.ByInstance)) {
		run := read.ByInstance[teamInstance]
		local, visible := staffingrex.RunningLaunch(run.state, run.panes)
		if run.Err == nil {
			locations, err := reader.LaunchPaneLocations(ctx, run.state)
			run.locations = locations
			if requireLocations || !visible {
				run.Err = err
			}
		}
		run.Workspaces = read.Workspaces
		read.ByInstance[teamInstance] = run
		if run.Err != nil {
			unread = errors.Join(unread, run.Err)
			continue
		}
		if visible {
			read.Runs = append(read.Runs, local)
		} else if len(run.locations) != 0 {
			read.Runs = append(read.Runs, staffingrex.RegisteredRun(run.state))
		}
	}
	read.Err = nil
	if len(read.Runs) == 0 {
		read.Err = unread
	}
	return read
}

func (s session) movedPane(member string) (staffingrex.PaneLocation, bool) {
	launch := s.state.Staffing()
	if launch == nil {
		return staffingrex.PaneLocation{}, false
	}
	attempt, registered := launch.Invocation(member)
	location, found := s.locations[attempt.Pane]
	return location, registered && found && location.Session.String() != s.state.Launch().Workspace.ID
}

func (s session) workspace(id string) staffingrex.Workspace {
	for _, space := range s.Workspaces {
		if space.ID == id && space.Label != "" {
			return space
		}
	}
	return staffingrex.Workspace{ID: id, Label: id}
}

func (s session) returnWindowHint(location staffingrex.PaneLocation) string {
	workspace := s.workspace(location.Session.String())
	return display.ReturnWindowHint(workspace.Label, location.Window.String(), workspace.ID, s.state.Launch().Workspace.ID)
}

func (s session) refuseMovedPane(member string) error {
	location, moved := s.movedPane(member)
	if !moved {
		return nil
	}
	return i18n.Errorf("rex.pane_moved", member, s.returnWindowHint(location))
}

func discoverSession(ctx context.Context, wanted string) session {
	reader, err := openRex(ctx)
	if err != nil {
		return session{Err: err}
	}
	defer reader.Close()
	var layout rexdriver.Layout
	if explicit, parseErr := name.ParseInstanceName(wanted); parseErr == nil {
		layout, err = reader.InstanceLayout(ctx, explicit)
	} else {
		layout, err = reader.Layout(ctx)
	}
	if err != nil {
		return session{Err: err}
	}
	return layoutSession(layout)
}

func layoutSession(layout rexdriver.Layout) session {
	read := session{Workspaces: layout.Workspaces(), ByInstance: make(map[string]session)}
	for _, run := range layout.Runs() {
		state := run.State()
		if err := run.Err(); err != nil {
			read.ByInstance[state.Name().String()] = session{Err: err, state: state}
			read.Err = errors.Join(read.Err, err)
			continue
		}
		tabs := staffingrex.CollectInstanceTabs(run.Tabs(), nil, run.Panes())
		if running, visible := staffingrex.RunningLaunch(state, run.Panes()); visible {
			read.Runs = append(read.Runs, running)
		}
		read.ByInstance[state.Name().String()] = session{Tabs: tabs, panes: run.Panes(), state: state}
	}
	if len(read.Runs) > 0 {
		read.Err = nil
	}
	return read
}

func snapshotSession(snapshot rexdriver.Snapshot) session {
	read := layoutSession(snapshot.Layout())
	stateDir, dirErr := statefile.DefaultDir()
	for _, run := range snapshot.Layout().Runs() {
		state := run.State()
		agents, err := snapshot.Agents(run)
		watching := run.Watching() || dirErr == nil && turnfile.Watching(stateDir, state.Name())
		inventory := session{Tabs: staffingrex.CollectInstanceTabs(run.Tabs(), agents, run.Panes()), Agents: agents, AgentsRead: err == nil, Err: err, state: state, panes: run.Panes(),
			watching: watching, Seen: make(map[string]activity.Watch, len(agents)), targets: make(map[string]rexdriver.ScreenTarget)}
		for _, agent := range agents {
			if !agent.StatusAt.IsZero() {
				inventory.Seen[agent.Name.String()] = activity.Watch{At: agent.StatusAt}
			}
			if target, ok := snapshot.Target(run, agent.Name); ok {
				inventory.targets[agent.Name.String()] = target
			}
		}
		read.ByInstance[state.Name().String()] = inventory
	}
	var unread error
	read.Runs = slices.DeleteFunc(read.Runs, func(run staffingrex.Running) bool {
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
