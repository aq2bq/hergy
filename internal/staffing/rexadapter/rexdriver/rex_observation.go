package rexdriver

import (
	"context"
	"errors"
	"slices"
	"strings"

	harness "github.com/aq2bq/hergy/internal/agentcli"

	staffing "github.com/aq2bq/hergy/internal/staffing"

	"github.com/aq2bq/hergy/internal/domain/name"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"

	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"

	"github.com/aq2bq/hergy/internal/rexclient/rexid"

	"github.com/aq2bq/hergy/internal/rexclient"
)

// Layout records workspace and window placement for one read.
type Layout struct {
	spaces []staffingrex.Workspace
	runs   []ObservedRun
}

// Workspaces returns the sessions in Rex order.
func (l Layout) Workspaces() []staffingrex.Workspace { return slices.Clone(l.spaces) }

// Runs returns the registered runs with their placements.
func (l Layout) Runs() []ObservedRun { return slices.Clone(l.runs) }

// ObservedRun ties one registration to the panes Rex placed for it.
type ObservedRun struct {
	state       staffingfile.Reading
	observation *byte
	tabs        []staffingrex.Tab
	panes       []staffingrex.Pane
	watching    bool
	err         error
}

// State returns the recorded run used to match this placement.
func (o ObservedRun) State() staffingfile.Reading { return o.state }

// Tabs returns windows that hold the run’s panes.
func (o ObservedRun) Tabs() []staffingrex.Tab { return slices.Clone(o.tabs) }

// Panes returns the run’s placed panes.
func (o ObservedRun) Panes() []staffingrex.Pane { return slices.Clone(o.panes) }

// Watching reports a live watcher process on the observed run's watcher block.
func (o ObservedRun) Watching() bool { return o.watching }

// Err reports a failed placement read for the run.
func (o ObservedRun) Err() error { return o.err }

// Snapshot adds member state to one layout observation.
type Snapshot struct {
	observation *byte
	layout      Layout
	members     map[staffing.LaunchRef]rexMembers
}

type rexMembers struct {
	agents  []staffingrex.Agent
	targets map[string]ScreenTarget
	err     error
}

// Layout returns the placement from this snapshot.
func (s Snapshot) Layout() Layout { return s.layout }

// Agents returns member state for a run in this snapshot.
func (s Snapshot) Agents(run ObservedRun) ([]staffingrex.Agent, error) {
	members, ok := s.members[run.state.Generation()]
	if !ok || run.observation != s.observation {
		return nil, ErrUnbound
	}
	return slices.Clone(members.agents), members.err
}

// Target identifies a live member whose screen can be read.
func (s Snapshot) Target(run ObservedRun, member name.Seen) (ScreenTarget, bool) {
	if run.observation != s.observation {
		return ScreenTarget{}, false
	}
	target, ok := s.members[run.state.Generation()].targets[member.String()]
	return target, ok
}

func (f *rexFeed) updateLayout(ctx context.Context, runs []staffingfile.Reading, retry bool) error {
	if f.listDirty {
		if err := f.refreshSessions(ctx); err != nil {
			return err
		}
	}
	for _, run := range runs {
		f.watchView(run)
	}
	for _, run := range f.tracked {
		f.watchView(run)
	}
	for id, view := range f.views {
		if !f.hasSession(id) {
			delete(f.views, id)
			f.forSessionBlocks(id, func(key rexBlockKey, _ *rexBlock) { delete(f.blocks, key) })
			continue
		}
		if err := f.updateView(ctx, id, view, retry); err != nil {
			return err
		}
	}
	return nil
}

func (f *rexFeed) refreshSessions(ctx context.Context) error {
	f.listDirty = false
	var list rexclient.SessionList
	if err := f.call(ctx, "session.list", struct{}{}, &list); err != nil {
		return err
	}
	spaces, err := sessionWorkspaces(list)
	if err != nil {
		f.failure = err
		return err
	}
	f.workspaces = spaces
	return nil
}

func (f *rexFeed) watchView(run staffingfile.Reading) {
	id := run.Launch().Workspace.ID
	if f.views[id] == nil && f.hasSession(id) {
		f.views[id] = &rexSessionView{}
	}
}

func (f *rexFeed) hasSession(id string) bool {
	return slices.ContainsFunc(f.workspaces, func(space staffingrex.Workspace) bool { return space.ID == id })
}

func (f *rexFeed) updateView(ctx context.Context, id string, current *rexSessionView, retry bool) error {
	if current.err != nil && !retry && current.revision == 0 {
		return nil
	}
	if !current.verify && current.err == nil && current.view.Session != "" && current.revision <= current.view.Revision {
		return nil
	}
	wanted := max(current.revision, current.view.Revision)
	current.revision = 0
	current.verify = false
	var view rexView
	err := f.call(ctx, "session.view", rexSessionInput(id), &view)
	if f.failure != nil {
		return f.failure
	}
	if missingRexTarget(err) && f.session.String() == "" {
		if err := f.refreshSessions(ctx); err != nil {
			return err
		}
		if !f.hasSession(id) {
			delete(f.views, id)
			return nil
		}
	}
	if err == nil {
		session, _ := rexid.ParseSession(id)
		err = view.validate(session)
	}
	if err == nil && view.Revision < wanted {
		err = errRexLayout
	}
	current.err = err
	if err == nil {
		current.view = view
	}
	return nil
}

func (f *rexFeed) reconcileBlocks() {
	owned := make(map[rexBlockKey]bool)
	for _, state := range f.tracked {
		id := state.Launch().Workspace.ID
		view := f.views[id]
		if view == nil || view.err != nil {
			continue
		}
		for _, attempt := range state.RexAttempts() {
			if !view.view.owns(attempt) {
				continue
			}
			key := rexBlockKey{id, attempt.BlockID}
			owned[key] = true
			old := f.blocks[key]
			if old == nil || old.attempt.ID != attempt.ID || old.run.Generation() != state.Generation() {
				block := &rexBlock{run: state, attempt: attempt, dirty: rexclient.BlockChanged}
				f.bump(block)
				f.blocks[key] = block
			}
		}
	}
	for key := range f.blocks {
		if !owned[key] {
			delete(f.blocks, key)
		}
	}
}

func (f *rexFeed) updateBlock(ctx context.Context, key rexBlockKey, block *rexBlock) error {
	wasMissing := missingRexTarget(block.err)
	block.read(func(method string, out any) error {
		return f.blockCall(ctx, key, method, struct{}{}, out)
	})
	if !wasMissing && missingRexTarget(block.err) {
		if view := f.views[key.session]; view != nil {
			view.verify = true
			f.bump(block)
		}
	}
	return f.failure
}

func (block *rexBlock) read(call func(string, any) error) {
	change := block.dirty
	block.dirty = 0
	readProcess := func() {
		process, err := rexclient.ReadProcess(call)
		block.process, block.err = rexProcess(process), err
		block.processRead = err == nil
	}
	if change&rexclient.ProcessChanged != 0 {
		readProcess()
	}
	if block.err != nil || block.process.LastExit != nil || block.attempt.Watcher {
		return
	}
	block.dirty &^= rexclient.StatusChanged
	reports, err := readStatusReports(call)
	block.err = err
	if err == nil {
		foreground := block.process.Foreground
		app := harness.Lookup(block.attempt.Kind).App()
		// An executable rename can change the reported owner without a process event.
		if foreground.PID != 0 && slices.ContainsFunc(reports, func(report rexStatus) bool {
			return report.App == app && report.Owner.PID == foreground.PID && !ownsRexProcess(foreground, report.Owner)
		}) {
			readProcess()
		}
	}
	block.status = matchRexStatus(block.process, reports, block.attempt.Kind)
}

func (block *rexBlock) agent(attempt staffingfile.RexAttempt) (staffingrex.Agent, error) {
	if block.err != nil {
		return staffingrex.Agent{}, block.err
	}
	if attempt.Watcher || block.process.LastExit != nil {
		return staffingrex.Agent{}, gone(name.PaneID(attempt.BlockID))
	}
	agent := rexAgent(attempt)
	agent.Status, agent.Title, agent.StatusAt = block.status.State, block.status.Title, block.status.Updated
	return agent, nil
}

func (f *rexFeed) settle(ctx context.Context, runs []staffingfile.Reading) error {
	retry := runs != nil
	for {
		if err := ctx.Err(); err != nil {
			f.failure = err
			return err
		}
		if err := f.drain(); err != nil {
			return err
		}
		if err := f.updateLayout(ctx, runs, retry); err != nil {
			return err
		}
		f.reconcileBlocks()
		for key, block := range f.blocks {
			if block.dirty != 0 {
				if err := f.updateBlock(ctx, key, block); err != nil {
					return err
				}
			}
		}
		if err := f.drain(); err != nil {
			return err
		}
		if !f.pending() {
			return nil
		}
		retry = false
	}
}

func (f *rexFeed) pending() bool {
	if f.listDirty {
		return true
	}
	for _, view := range f.views {
		if view.verify || view.revision > view.view.Revision {
			return true
		}
	}
	for _, block := range f.blocks {
		if block.dirty != 0 {
			return true
		}
	}
	return false
}

func (f *rexFeed) layout(runs []staffingfile.Reading) Layout {
	out := Layout{spaces: slices.Clone(f.workspaces)}
	for _, state := range runs {
		run := ObservedRun{state: state}
		if view := f.views[state.Launch().Workspace.ID]; view != nil {
			run.err = view.err
			if view.err == nil {
				run.tabs, run.panes = rexTabs(view.view, state), rexPanes(view.view, state)
				if attempt, ok := state.RexAttempt(state.Name().Observation().Watcher().String()); ok && attempt.Watcher {
					block := f.blocks[rexBlockKey{view.view.Session, attempt.BlockID}]
					run.watching = block != nil && block.err == nil && staffingrex.WatcherProcess(rexclient.Process(block.process), state.Launch().Executable)
				}
			}
		}
		out.runs = append(out.runs, run)
	}
	return out
}

func (f *rexFeed) snapshot(runs []staffingfile.Reading) Snapshot {
	layout := f.layout(runs)
	observation := new(byte)
	out := Snapshot{layout: layout, observation: observation, members: make(map[staffing.LaunchRef]rexMembers)}
	for i := range layout.runs {
		run := &layout.runs[i]
		run.observation = observation
		out.members[run.state.Generation()] = f.members(*run)
	}
	return out
}

func (f *rexFeed) members(run ObservedRun) rexMembers {
	result := rexMembers{err: run.err, targets: make(map[string]ScreenTarget)}
	session := run.state.Launch().Workspace.ID
	view := f.views[session]
	if view == nil || view.err != nil {
		return result
	}
	placements := staffingrex.VisibleInvocations(rexclient.SessionView(view.view), run.state.Staffing().Invocations())
	for _, placement := range placements {
		attempt := staffingfile.FromAttempt(placement)
		key := rexBlockKey{session, attempt.BlockID}
		block := f.blocks[key]
		if block == nil || block.attempt.ID != attempt.ID || block.run.Generation() != run.state.Generation() {
			continue
		}
		agent, err := block.agent(attempt)
		if staffingrex.Is(err, staffingrex.Gone) || (f.session.String() != "" && closedRexBlock(err)) {
			continue
		}
		if err != nil {
			result.err = err
			continue
		}
		result.agents = append(result.agents, agent)
		result.targets[attempt.Label] = ScreenTarget{connection: f.control, key: key, version: block.version, run: run.state, attempt: attempt}
	}
	slices.SortFunc(result.agents, func(a, b staffingrex.Agent) int { return strings.Compare(a.Name.String(), b.Name.String()) })
	return result
}

func missingRexTarget(err error) bool {
	var api *rexclient.APIError
	return errors.As(err, &api) && (api.Code == "not_found" || api.Code == "session_not_found")
}

func closedRexBlock(err error) bool {
	api, ok := errors.AsType[*rexclient.APIError](err)
	return ok && api.Code == "not_found"
}
