package host

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/aq2bq/hergy/internal/domain/name"
	observedname "github.com/aq2bq/hergy/internal/ops/internal/name"
	"github.com/aq2bq/hergy/internal/ops/internal/rexcli"
	"github.com/aq2bq/hergy/internal/ops/internal/runningstate"
	"github.com/aq2bq/hergy/internal/ops/internal/terminal"
	"github.com/aq2bq/hergy/internal/ops/internal/terminal/rexid"
)

type rexView struct {
	Session  string `json:"session_id"`
	Revision uint64
	Label    string
	Windows  []rexWindow
}

type rexWindow struct {
	ID     string `json:"window_id"`
	Label  string
	Layers []struct {
		Layout rexNode
		Blocks []struct {
			ID    string `json:"block_id"`
			Label string
		}
	}
}

func readRexView(ctx context.Context, run rexCommand, id rexid.Session) (rexView, error) {
	view, err := rexJSON[rexView](ctx, run, nil, "api", "call", "-s", id.String(), "session.view")
	if err != nil {
		return rexView{}, err
	}
	return view, view.validate(id)
}

func (view rexView) validate(id rexid.Session) error {
	if view.Session != id.String() {
		return ErrUnbound
	}
	for _, window := range view.Windows {
		if _, err := rexid.ParseWindow(window.ID); err != nil {
			return err
		}
		for _, layer := range window.Layers {
			for _, block := range layer.Blocks {
				if _, err := rexid.ParseBlock(block.ID); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (r *Rex) current() (runningstate.State, error) {
	run, exists, err := r.store.Read(r.team)
	if err != nil {
		return runningstate.State{}, err
	}
	if !exists || run.Generation() != r.generation {
		return runningstate.State{}, runningstate.ErrRunChanged
	}
	return run, nil
}

func (view rexView) owns(a runningstate.RexAttempt) bool {
	for _, window := range view.Windows {
		if window.ID != a.WindowID {
			continue
		}
		for _, layer := range window.Layers {
			for _, block := range layer.Blocks {
				if block.ID == a.BlockID && block.Label == a.Label {
					return true
				}
			}
		}
	}
	return false
}

func rexTabs(view rexView, run runningstate.State) []terminal.Tab {
	windows := make(map[string]bool)
	for _, a := range run.RexAttempts() {
		if view.owns(a) {
			windows[a.WindowID] = true
		}
	}
	var tabs []terminal.Tab
	for _, window := range view.Windows {
		if windows[window.ID] {
			tabs = append(tabs, terminal.Tab{ID: window.ID, Label: observedname.Observe(window.Label), WorkspaceID: view.Session})
		}
	}
	return tabs
}

// RexTabs reads one session and returns only registered windows in that session.
func RexTabs(ctx context.Context, states []runningstate.State) ([]terminal.Tab, error) {
	if len(states) == 0 {
		return nil, nil
	}
	id, err := rexid.ParseSession(states[0].Launch().Workspace.ID)
	if err != nil {
		return nil, err
	}
	view, err := readRexViewForDiscovery(ctx, rexcli.Run, id)
	if err != nil {
		return nil, err
	}
	var tabs []terminal.Tab
	for _, state := range states {
		if state.Launch().Workspace.ID != id.String() {
			return nil, ErrUnbound
		}
		tabs = append(tabs, rexTabs(view, state)...)
	}
	return tabs, nil
}

// A failed boot can leave a registration after its session was closed.
// A successful inventory can establish that the recorded session is gone.
func readRexViewForDiscovery(ctx context.Context, run rexCommand, id rexid.Session) (rexView, error) {
	view, err := readRexView(ctx, run, id)
	if err == nil {
		return view, nil
	}
	sessions, listErr := rexSessions(ctx, func(ctx context.Context, args ...string) ([]byte, error) {
		return run(ctx, nil, args...)
	})
	if listErr == nil && !slices.ContainsFunc(sessions, func(s rexSessionInfo) bool { return s.ID == id.String() }) {
		return rexView{Session: id.String()}, nil
	}
	return rexView{}, err
}

func (r *Rex) observation() (rexView, runningstate.State, error) {
	view, err := readRexView(r.ctx, r.command(), r.session)
	if err != nil {
		return rexView{}, runningstate.State{}, err
	}
	run, err := r.current()
	return view, run, err
}

// Tabs reads visible Rex tabs in the session.
func (r *Rex) Tabs() ([]terminal.Tab, error) {
	view, state, err := r.observation()
	if err != nil {
		return nil, err
	}
	return rexTabs(view, state), nil
}

// Panes reads visible Rex panes in the session.
func (r *Rex) Panes() ([]terminal.Pane, error) {
	view, state, err := r.observation()
	if err != nil {
		return nil, err
	}
	return rexPanes(view, state), nil
}

func rexPanes(view rexView, state runningstate.State) []terminal.Pane {
	var panes []terminal.Pane
	for _, a := range state.RexAttempts() {
		if view.owns(a) {
			panes = append(panes, terminal.Pane{ID: name.PaneID(a.BlockID), Label: observedname.Observe(a.Label), TabID: a.WindowID})
		}
	}
	return panes
}

// PaneLabels reads pane labels before the launch reserves a team.
func (s Start) PaneLabels() ([]string, error) { return s.driver.PaneLabels() }

// PaneLabels reads current pane labels in the session.
func (r *Rex) PaneLabels() ([]string, error) {
	view, err := readRexView(r.ctx, r.command(), r.session)
	if err != nil {
		return nil, err
	}
	var labels []string
	for _, window := range view.Windows {
		for _, layer := range window.Layers {
			for _, block := range layer.Blocks {
				labels = append(labels, block.Label)
			}
		}
	}
	return labels, nil
}

// LiveAgents reads the active managed agents in the session.
func (r *Rex) LiveAgents() ([]terminal.Agent, error) {
	view, run, err := r.observation()
	if err != nil {
		return nil, err
	}
	var agents []terminal.Agent
	for _, a := range run.RexAttempts() {
		if a.Kind == "" || !view.owns(a) {
			continue
		}
		agent, err := r.agent(a)
		if terminal.Is(err, terminal.Gone) {
			continue
		}
		if err != nil {
			return nil, err
		}
		agents = append(agents, agent)
	}
	slices.SortFunc(agents, func(a, b terminal.Agent) int {
		if a.Name.String() < b.Name.String() {
			return -1
		}
		if a.Name == b.Name {
			return 0
		}
		return 1
	})
	return agents, nil
}

func (r *Rex) placement(target name.Target) (runningstate.RexAttempt, error) {
	view, run, err := r.observation()
	if err != nil {
		return runningstate.RexAttempt{}, err
	}
	for _, a := range run.RexAttempts() {
		if a.Label != target.String() && a.BlockID != target.String() {
			continue
		}
		if view.owns(a) {
			return a, nil
		}
	}
	return runningstate.RexAttempt{}, gone(target)
}

func gone(target name.Target) error {
	return &terminal.Failure{Kind: terminal.Gone, Cause: fmt.Errorf("rex target %s has no matching block or process", target.String())}
}

// FindPane finds the pane for a managed target.
func (r *Rex) FindPane(target name.Target) (name.PaneID, error) {
	a, err := r.placement(target)
	return name.PaneID(a.BlockID), err
}

// Lookup reads the current agent in the target pane.
func (r *Rex) Lookup(target name.Target) (terminal.Agent, error) {
	a, err := r.placement(target)
	if err != nil {
		return terminal.Agent{}, err
	}
	return r.agent(a)
}

// RetainedSession reads the agent session remembered for the target.
func (r *Rex) RetainedSession(target name.Target) (terminal.Agent, error) {
	a, err := r.placement(target)
	if err != nil {
		return terminal.Agent{}, err
	}
	return rexAgent(a), nil
}

func rexAgent(a runningstate.RexAttempt) terminal.Agent {
	result := terminal.Agent{Name: observedname.Observe(a.Label), Kind: a.Kind, PaneID: name.PaneID(a.BlockID), TabID: a.WindowID}
	if a.SeenBlockID == a.BlockID && a.SessionID != "" {
		result.Session = terminal.ObserveSession("rex-turn-done", a.Kind, "id", a.SessionID)
	}
	return result
}

func (r *Rex) agent(a runningstate.RexAttempt) (terminal.Agent, error) {
	block, err := rexid.ParseBlock(a.BlockID)
	if err != nil {
		return terminal.Agent{}, err
	}
	p, err := r.process(block)
	if err != nil {
		return terminal.Agent{}, err
	}
	if p.LastExit != nil || a.Kind == "" {
		return terminal.Agent{}, gone(name.PaneID(a.BlockID))
	}
	reports, err := r.statuses(block)
	if err != nil {
		return terminal.Agent{}, err
	}
	status := matchRexStatus(p, reports, a.Kind)
	result := rexAgent(a)
	result.Status, result.Title, result.StatusAt = status.State, status.Title, status.Updated
	return result, nil
}

type rexProcessIdentity struct {
	PID  int
	Name string
	Cwd  string
}

type rexProcess struct {
	Foreground rexProcessIdentity
	Child      rexProcessIdentity
	LastExit   *struct {
		Code int `json:"exit_code"`
	} `json:"last_exit"`
}

type rexStatus struct {
	State, App, Title string
	Updated           time.Time `json:"updated_at"`
	Owner             rexProcessIdentity
}

func rexBlockRead[T any](r *Rex, block rexid.Block, method string) (T, error) {
	return rexJSON[T](r.ctx, r.command(), nil, "block", "call", "-s", r.session.String(), "-b", block.String(), method)
}

func (r *Rex) process(block rexid.Block) (rexProcess, error) {
	return rexBlockRead[rexProcess](r, block, "process")
}

func (r *Rex) statuses(block rexid.Block) ([]rexStatus, error) {
	res, err := rexBlockRead[struct{ Records []rexStatus }](r, block, "program_status")
	return res.Records, err
}

func matchRexStatus(proc rexProcess, statuses []rexStatus, kind string) rexStatus {
	var best rexStatus
	app := kind
	if kind == "claude" {
		app = "claude-code"
	}
	for _, status := range statuses {
		if proc.Foreground.PID == 0 || status.Owner.PID != proc.Foreground.PID || status.Owner.Name != proc.Foreground.Name || status.App != app {
			continue
		}
		if rank(status.State) > rank(best.State) || (rank(status.State) == rank(best.State) && status.Updated.After(best.Updated)) {
			best = status
		}
	}
	return best
}

func rank(state string) int {
	switch state {
	case "blocked":
		return 4
	case "working":
		return 3
	case "error":
		return 2
	case "idle", "done":
		return 1
	default:
		return 0
	}
}

func (r *Rex) blockFor(target name.Target) (rexid.Block, error) {
	a, err := r.placement(target)
	if err != nil {
		return rexid.Block{}, err
	}
	return rexid.ParseBlock(a.BlockID)
}

func (r *Rex) capture(block rexid.Block) (string, error) {
	out, err := r.command()(r.ctx, nil, "capture", "-s", r.session.String(), "-b", block.String(), "--trim", "--unwrap")
	return string(out), err
}

func (r *Rex) Read(target name.Target) (string, error) {
	block, err := r.blockFor(target)
	if err != nil {
		return "", err
	}
	return r.capture(block)
}

// Vacant reports whether the given pane has a running process.
func (r *Rex) Vacant(pane name.PaneID) (bool, error) {
	block, err := r.blockFor(pane)
	if err != nil {
		return false, err
	}
	p, err := r.process(block)
	return p.LastExit != nil && p.Foreground.PID == 0 && p.Child.PID == 0, err
}

// Focus focuses the target pane.
func (r *Rex) Focus(target name.Target) error {
	block, err := r.blockFor(target)
	if err != nil {
		return err
	}
	return r.api("session.focus_block", map[string]any{"block_id": block.String()})
}

// Interrupt sends an interrupt to the target pane.
func (r *Rex) Interrupt(target name.Target) error {
	block, err := r.blockFor(target)
	if err != nil {
		return err
	}
	_, err = r.command()(r.ctx, nil, "send-key", "-s", r.session.String(), "-b", block.String(), "escape")
	return err
}

var errRexLayout = errors.New("rex placement changed")
