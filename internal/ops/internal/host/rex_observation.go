package host

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/ops/internal/runningstate"
	"github.com/aq2bq/hergy/internal/ops/internal/terminal"
	"github.com/aq2bq/hergy/internal/ops/internal/terminal/rexid"
)

type Layout struct {
	spaces []terminal.Workspace
	runs   []ObservedRun
}

func (l Layout) Workspaces() []terminal.Workspace { return slices.Clone(l.spaces) }
func (l Layout) Runs() []ObservedRun              { return slices.Clone(l.runs) }

type ObservedRun struct {
	state runningstate.State
	tabs  []terminal.Tab
	panes []terminal.Pane
	err   error
}

func (o ObservedRun) State() runningstate.State { return o.state }
func (o ObservedRun) Tabs() []terminal.Tab      { return slices.Clone(o.tabs) }
func (o ObservedRun) Panes() []terminal.Pane    { return slices.Clone(o.panes) }
func (o ObservedRun) Err() error                { return o.err }

type Snapshot struct {
	layout  Layout
	members map[runningstate.Generation]rexMembers
}

type rexMembers struct {
	agents  []terminal.Agent
	targets map[string]ScreenTarget
	err     error
}

func (s Snapshot) Layout() Layout { return s.layout }

func (s Snapshot) Agents(run ObservedRun) ([]terminal.Agent, error) {
	members, ok := s.members[run.state.Generation()]
	if !ok {
		return nil, ErrUnbound
	}
	return slices.Clone(members.agents), members.err
}

func (s Snapshot) Target(run ObservedRun, member name.Seen) (ScreenTarget, bool) {
	target, ok := s.members[run.state.Generation()].targets[member.String()]
	return target, ok
}

func (f *rexFeed) updateLayout(ctx context.Context, runs []runningstate.State, retry bool) error {
	if f.listDirty {
		f.listDirty = false
		var list rexSessionList
		if err := f.call(ctx, "session.list", struct{}{}, &list); err != nil {
			return err
		}
		spaces, err := list.workspaces()
		if err != nil {
			return err
		}
		f.workspaces = spaces
	}
	for _, run := range runs {
		id := run.Launch().Workspace.ID
		if !f.hasSession(id) {
			continue
		}
		if f.views[id] == nil {
			f.views[id] = &rexSessionView{}
		}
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

func (f *rexFeed) hasSession(id string) bool {
	return slices.ContainsFunc(f.workspaces, func(space terminal.Workspace) bool { return space.ID == id })
}

func (f *rexFeed) updateView(ctx context.Context, id string, current *rexSessionView, retry bool) error {
	if current.err != nil && !retry && current.revision == 0 {
		return nil
	}
	if current.err == nil && current.view.Session != "" && current.revision <= current.view.Revision {
		return nil
	}
	current.revision = 0
	var view rexView
	err := f.call(ctx, "session.view", rexSessionInput(id), &view)
	if f.failure != nil {
		return f.failure
	}
	if err == nil {
		session, _ := rexid.ParseSession(id)
		err = view.validate(session)
	}
	if err == nil && view.Revision < current.view.Revision {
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
			if attempt.Kind == "" || !view.view.owns(attempt) {
				continue
			}
			key := rexBlockKey{id, attempt.BlockID}
			owned[key] = true
			old := f.blocks[key]
			if old == nil || old.attempt.ID != attempt.ID || old.run.Generation() != state.Generation() {
				block := &rexBlock{run: state, attempt: attempt, dirty: rexBlockChanged}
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
	change := block.dirty
	block.dirty = 0
	if change&rexProcessChanged != 0 {
		block.process = rexProcess{}
		block.err = f.blockCall(ctx, key, "process", struct{}{}, &block.process)
	}
	if block.err == nil && block.process.LastExit == nil {
		block.dirty &^= rexStatusChanged
		var reports struct{ Records []rexStatus }
		block.err = f.blockCall(ctx, key, "program_status", struct{}{}, &reports)
		block.status = matchRexStatus(block.process, reports.Records, block.attempt.Kind)
	}
	return f.failure
}

func (f *rexFeed) settle(ctx context.Context, runs []runningstate.State) error {
	retry := runs != nil
	if retry {
		for _, block := range f.blocks {
			if block.err != nil {
				block.dirty |= rexBlockChanged
			}
		}
	}
	for {
		if err := ctx.Err(); err != nil {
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
		if view.revision > view.view.Revision {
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

func (f *rexFeed) layout(runs []runningstate.State) Layout {
	out := Layout{spaces: slices.Clone(f.workspaces)}
	for _, state := range runs {
		run := ObservedRun{state: state}
		if view := f.views[state.Launch().Workspace.ID]; view != nil {
			run.err = view.err
			if view.err == nil {
				run.tabs, run.panes = rexTabs(view.view, state), rexPanes(view.view, state)
			}
		}
		out.runs = append(out.runs, run)
	}
	return out
}

func (f *rexFeed) snapshot(runs []runningstate.State) Snapshot {
	layout := f.layout(runs)
	out := Snapshot{layout: layout, members: make(map[runningstate.Generation]rexMembers)}
	for _, run := range layout.runs {
		out.members[run.state.Generation()] = f.members(run)
	}
	return out
}

func (f *rexFeed) members(run ObservedRun) rexMembers {
	result := rexMembers{err: run.err, targets: make(map[string]ScreenTarget)}
	for _, attempt := range run.state.RexAttempts() {
		key := rexBlockKey{run.state.Launch().Workspace.ID, attempt.BlockID}
		block := f.blocks[key]
		if block == nil || block.attempt.ID != attempt.ID || block.run.Generation() != run.state.Generation() {
			continue
		}
		if block.err != nil {
			var api *rexAPIError
			if !errors.As(block.err, &api) || api.Code != "not_found" {
				result.err = block.err
			}
			continue
		}
		if block.process.LastExit != nil {
			continue
		}
		agent := rexAgent(attempt)
		agent.Status, agent.Title, agent.StatusAt = block.status.State, block.status.Title, block.status.Updated
		result.agents = append(result.agents, agent)
		result.targets[attempt.Label] = ScreenTarget{connection: f.control, key: key, version: block.version, run: run.state, attempt: attempt}
	}
	slices.SortFunc(result.agents, func(a, b terminal.Agent) int { return strings.Compare(a.Name.String(), b.Name.String()) })
	return result
}
