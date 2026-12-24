package host

import (
	"errors"
	"fmt"
	"path"
	"slices"
	"time"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/ops/internal/harness"
	"github.com/aq2bq/hergy/internal/ops/internal/host/internal/rexcmd"
	observedname "github.com/aq2bq/hergy/internal/ops/internal/name"
	"github.com/aq2bq/hergy/internal/ops/internal/runningstate"
	"github.com/aq2bq/hergy/internal/ops/internal/terminal"
	"github.com/aq2bq/hergy/internal/ops/internal/terminal/rexid"
)

type rexView struct {
	Session  string `json:"session_id"`
	Active   string `json:"active_window_id"`
	Revision uint64
	Label    string
	Windows  []rexWindow
}

type rexWindow struct {
	ID     string `json:"window_id"`
	Focus  string `json:"focused_block_id"`
	Label  string
	Layers []struct {
		Layout rexNode
		Blocks []struct {
			ID    string `json:"block_id"`
			Label string
		}
	}
}

func (view rexView) focuses(block string) bool {
	return slices.ContainsFunc(view.Windows, func(w rexWindow) bool { return w.ID == view.Active && w.Focus == block })
}

func (r *Rex) readView(id rexid.Session) (rexView, error) {
	var view rexView
	if err := r.call("session.view", rexSessionInput(id.String()), &view); err != nil {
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

func (r *Rex) observation() (rexView, runningstate.State, error) {
	view, err := r.readView(r.session)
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
	return visiblePanes(view, state.OwnedRexPanes()), nil
}

func rexPanes(view rexView, state runningstate.State) []terminal.Pane {
	return visiblePanes(view, state.RexAttempts())
}

func visiblePanes(view rexView, attempts []runningstate.RexAttempt) []terminal.Pane {
	var panes []terminal.Pane
	for _, a := range attempts {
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
	view, err := r.readView(r.session)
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
		if a.Kind.IsZero() || !view.owns(a) {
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
	return rexPlacement(view, run, target)
}

func rexPlacement(view rexView, run runningstate.State, target name.Target) (runningstate.RexAttempt, error) {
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

// FindPane finds the pane for a managed target. An absent pane has an empty ID.
func (r *Rex) FindPane(target name.Target) (name.PaneID, error) {
	a, _, err := terminal.Optional(r.placement(target))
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
		result.Session = terminal.ObserveSession("rex-turn-done", a.Kind.String(), "id", a.SessionID)
	}
	return result
}

func (r *Rex) agent(a runningstate.RexAttempt) (terminal.Agent, error) {
	return rexFromControl(r, func(call func(string, any, any) error) (terminal.Agent, error) {
		block := rexBlock{attempt: a, dirty: rexBlockChanged}
		block.read(func(method string, out any) error {
			return call(terminalMethod+method, map[string]any{"session_id": r.session.String(), "block_id": a.BlockID, "args": struct{}{}}, out)
		})
		return block.agent(a)
	})
}

type rexProcessIdentity = harness.RexProcessIdentity

// ownsRexProcess identifies the process that filed a status report, even if an update
// has renamed its executable since it started.
func ownsRexProcess(foreground, owner rexProcessIdentity) bool {
	return foreground.PID != 0 && owner.PID == foreground.PID &&
		(owner.Name == foreground.Name || (foreground.Argv0 != "" && owner.Name == path.Base(foreground.Argv0)))
}

type rexProcess struct {
	Foreground rexProcessIdentity
	Child      rexProcessIdentity
	Ancestors  []rexProcessIdentity
	LastExit   *struct {
		Code int `json:"exit_code"`
	} `json:"last_exit"`
}

func (p rexProcess) isWatcher(bin string) bool {
	fg := p.Foreground
	if p.LastExit != nil || fg.PID <= 0 {
		return false
	}
	if bin == "" || bin == "hergy" {
		return fg.Name == "hergy" && path.Base(fg.Path) == "hergy"
	}
	return fg.Path == bin || fg.Argv0 == bin
}

type rexStatus struct {
	State   string
	App     agentkind.RexName
	Title   string
	Updated time.Time `json:"updated_at"`
	Owner   rexProcessIdentity
}

func rexBlockRead[T any](r *Rex, block rexid.Block, method string) (T, error) {
	var result T
	err := r.call(terminalMethod+method, map[string]any{"session_id": r.session.String(), "block_id": block.String(), "args": struct{}{}}, &result)
	return result, err
}

func (r *Rex) process(block rexid.Block) (rexProcess, error) {
	return rexBlockRead[rexProcess](r, block, "process")
}

func (r *Rex) statuses(block rexid.Block) ([]rexStatus, error) {
	res, err := rexBlockRead[struct{ Records []rexStatus }](r, block, "program_status")
	return res.Records, err
}

func matchRexStatus(proc rexProcess, statuses []rexStatus, kind agentkind.Kind) rexStatus {
	var best rexStatus
	app := harness.Lookup(kind).App()
	for _, status := range statuses {
		if !ownsRexProcess(proc.Foreground, status.Owner) || status.App != app {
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
	return rexFromControl(r, func(call func(string, any, any) error) (string, error) {
		return formatRex(func(method string, args, out any) error {
			return call(terminalMethod+method, map[string]any{"session_id": r.session.String(), "block_id": block.String(), "args": args}, out)
		}, func() bool { return true })
	})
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
	return p.exited(), err
}

func (p rexProcess) exited() bool {
	return p.LastExit != nil && p.Foreground.PID == 0 && p.Child.PID == 0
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
	return rexcmd.Escape(r.ctx, r.session.String(), block.String())
}

var errRexLayout = errors.New("rex placement changed")
