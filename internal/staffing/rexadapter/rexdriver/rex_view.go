package rexdriver

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	harness "github.com/aq2bq/hergy/internal/agentcli"
	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/domain/name"

	"github.com/aq2bq/hergy/internal/rexclient/rexid"

	"github.com/aq2bq/hergy/internal/rexclient"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter"
	"github.com/aq2bq/hergy/internal/staffing/statefile"
)

type rexView rexclient.SessionView
type rexWindow = rexclient.WindowView

func (view rexView) validate(id rexid.Session) error {
	err := rexclient.SessionView(view).Validate(id)
	if errors.Is(err, rexclient.ErrViewSession) {
		return ErrUnbound
	}
	return err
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

func (r *Rex) current() (statefile.Reading, error) {
	run, exists, err := r.store.Read(r.team)
	if err != nil {
		return statefile.Reading{}, err
	}
	if !exists || run.Generation() != r.generation {
		return statefile.Reading{}, statefile.ErrRunChanged
	}
	return run, nil
}

func (view rexView) owns(a statefile.RexAttempt) bool {
	return rexadapter.PaneWindow(rexclient.SessionView(view), staffing.PaneRef(a.BlockID)) != ""
}

func rexTabs(view rexView, run statefile.Reading) []rexadapter.Tab {
	windows := make(map[string]bool)
	for _, pane := range rexPanes(view, run) {
		windows[pane.TabID] = true
	}
	var tabs []rexadapter.Tab
	for _, window := range view.Windows {
		if windows[window.ID] {
			tabs = append(tabs, rexadapter.Tab{ID: window.ID, Label: name.Observe(window.Label), WorkspaceID: view.Session})
		}
	}
	return tabs
}

func (r *Rex) observation() (rexView, statefile.Reading, error) {
	view, err := r.readView(r.session)
	if err != nil {
		return rexView{}, statefile.Reading{}, err
	}
	run, err := r.current()
	return view, run, err
}

// Tabs reads visible Rex tabs in the session.
func (r *Rex) Tabs() ([]rexadapter.Tab, error) {
	view, state, err := r.observation()
	if err != nil {
		return nil, err
	}
	return rexTabs(view, state), nil
}

// Panes reads visible owned panes, including panes awaiting replacement cleanup.
func (r *Rex) Panes() ([]rexadapter.Pane, error) {
	view, state, err := r.observation()
	if err != nil {
		return nil, err
	}
	var panes []rexadapter.Pane
	for _, owned := range state.Staffing().PlanDown().Placements() {
		if window := rexadapter.PaneWindow(rexclient.SessionView(view), owned.Pane); window != "" {
			panes = append(panes, rexadapter.Pane{ID: name.PaneID(owned.Pane), Label: name.Observe(owned.Label), TabID: window})
		}
	}
	return panes, nil
}

// DownInventory reads ownership and pane visibility from the same observation.
func (r *Rex) DownInventory() (staffing.Down, []rexadapter.Pane, error) {
	plan, locations, err := r.LaunchPaneLocations()
	if err != nil {
		return staffing.Down{}, nil, err
	}
	var panes []rexadapter.Pane
	for _, placement := range plan.Placements() {
		if location, found := locations[placement.Pane]; found {
			panes = append(panes, rexadapter.Pane{ID: name.PaneID(placement.Pane), Label: name.Observe(placement.Label), TabID: location.Window.String()})
		}
	}
	return plan, panes, nil
}

// A removed source session does not prove its registered blocks are gone.
func (r *Rex) readDownView() (rexView, error) {
	view, err := r.readView(r.session)
	var api *rexclient.APIError
	if errors.As(err, &api) && api.Code == "session_not_found" {
		return rexView{}, nil
	}
	return view, err
}

func rexPanes(view rexView, state statefile.Reading) []rexadapter.Pane {
	var panes []rexadapter.Pane
	for _, attempt := range state.RexAttempts() {
		if window := rexadapter.PaneWindow(rexclient.SessionView(view), staffing.PaneRef(attempt.BlockID)); window != "" {
			panes = append(panes, rexadapter.Pane{ID: name.PaneID(attempt.BlockID), Label: name.Observe(attempt.Label), TabID: window})
		}
	}
	return panes
}

// PaneLabels reads pane labels before the launch reserves a team instance.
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
func (r *Rex) LiveAgents() ([]rexadapter.Agent, error) {
	view, run, err := r.observation()
	if err != nil {
		return nil, err
	}
	var agents []rexadapter.Agent
	for _, invocation := range rexadapter.VisibleInvocations(rexclient.SessionView(view), run.Staffing().Invocations()) {
		agent, err := r.agent(statefile.FromAttempt(invocation))
		if rexadapter.Is(err, rexadapter.Gone) {
			continue
		}
		if err != nil {
			return nil, err
		}
		agents = append(agents, agent)
	}
	slices.SortFunc(agents, func(a, b rexadapter.Agent) int {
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

func (r *Rex) placement(target name.Target) (statefile.RexAttempt, error) {
	view, run, err := r.observation()
	if err != nil {
		return statefile.RexAttempt{}, err
	}
	return rexPlacement(view, run, target)
}

func rexPlacement(view rexView, run statefile.Reading, target name.Target) (statefile.RexAttempt, error) {
	label := target.String()
	for _, attempt := range run.RexAttempts() {
		if attempt.Label != label && attempt.BlockID != label {
			continue
		}
		if window := rexadapter.PaneWindow(rexclient.SessionView(view), staffing.PaneRef(attempt.BlockID)); window != "" {
			attempt.WindowID = window
			return attempt, nil
		}
	}
	return statefile.RexAttempt{}, gone(target)
}

func gone(target name.Target) error {
	return &rexadapter.Failure{Kind: rexadapter.Gone, Cause: fmt.Errorf("rex target %s has no matching block or process", target.String())}
}

// FindPane finds the pane for a managed target. An absent pane has an empty ID.
func (r *Rex) FindPane(target name.Target) (name.PaneID, error) {
	a, _, err := rexadapter.Optional(r.placement(target))
	return name.PaneID(a.BlockID), err
}

// Lookup reads the current agent in the target pane.
func (r *Rex) Lookup(target name.Target) (rexadapter.Agent, error) {
	a, err := r.placement(target)
	if err != nil {
		return rexadapter.Agent{}, err
	}
	return r.agent(a)
}

// RetainedSession reads the agent session remembered for the target.
func (r *Rex) RetainedSession(target name.Target) (rexadapter.Agent, error) {
	a, err := r.placement(target)
	if err != nil {
		return rexadapter.Agent{}, err
	}
	return rexAgent(a), nil
}

func rexAgent(a statefile.RexAttempt) rexadapter.Agent {
	result := rexadapter.Agent{Name: name.Observe(a.Label), Kind: a.Kind, PaneID: name.PaneID(a.BlockID), TabID: a.WindowID}
	if a.SeenBlockID == a.BlockID && a.SessionID != "" {
		result.Session = rexadapter.ObserveSession("rex-turn-done", a.Kind.String(), "id", a.SessionID)
	}
	return result
}

func (r *Rex) agent(a statefile.RexAttempt) (rexadapter.Agent, error) {
	return rexFromControl(r, func(call func(string, any, any) error) (rexadapter.Agent, error) {
		block := rexBlock{attempt: a, dirty: rexclient.BlockChanged}
		block.read(func(method string, out any) error {
			return call(terminalMethod+method, map[string]any{"session_id": r.session.String(), "block_id": a.BlockID, "args": struct{}{}}, out)
		})
		return block.agent(a)
	})
}

// LocatedAgentReading retains the same process and readiness information read
// for a local agent, with the caller supplying its actual Rex location.
type LocatedAgentReading struct {
	Agent   rexadapter.Agent
	Process rexclient.Process
}

// ReadLocatedAgent observes a block in the session that currently holds it.
func (r *RexReader) ReadLocatedAgent(ctx context.Context, placement staffing.Invocation, location rexadapter.PaneLocation) (LocatedAgentReading, error) {
	return rexRead(ctx, r, func(ctx context.Context, feed *rexFeed) (LocatedAgentReading, error) {
		placement.Window = location.Window.String()
		attempt := statefile.FromAttempt(placement)
		key := rexBlockKey{location.Session.String(), attempt.BlockID}
		block := rexBlock{attempt: attempt, dirty: rexclient.BlockChanged}
		block.read(func(method string, out any) error {
			return feed.blockCall(ctx, key, method, struct{}{}, out)
		})
		agent, err := block.agent(attempt)
		if rexadapter.Is(err, rexadapter.Gone) {
			err = nil
		}
		return LocatedAgentReading{Agent: agent, Process: rexclient.Process(block.process)}, err
	})
}

type rexProcessIdentity = harness.RexProcessIdentity

// ownsRexProcess ties a status report to the foreground, including after its executable is renamed.
func ownsRexProcess(foreground, owner rexProcessIdentity, program string) bool {
	// Wrapped programs rely on the reported owner's name.
	if program == "" {
		program = owner.Name
	}
	return foreground.PID != 0 && owner.PID == foreground.PID &&
		(owner.Name == foreground.Name || foreground.MatchesProgram(program))
}

type rexProcess rexclient.Process

type rexStatus struct {
	status  rexclient.Status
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
	observed, err := rexclient.ReadProcess(func(method string, out any) error {
		return rexclient.BlockCall(r.call, r.session.String(), block.String(), method, struct{}{}, out)
	})
	return rexProcess(observed), err
}

func (r *Rex) statuses(block rexid.Block) ([]rexStatus, error) {
	return readStatusReports(func(method string, out any) error {
		return rexclient.BlockCall(r.call, r.session.String(), block.String(), method, struct{}{}, out)
	})
}

func readStatusReports(call func(string, any) error) ([]rexStatus, error) {
	reports, err := rexclient.ReadProgramStatuses(call)
	if len(reports) == 0 {
		return nil, err
	}
	statuses := make([]rexStatus, 0, len(reports))
	for _, report := range reports {
		statuses = append(statuses, rexStatus{status: report.Status(), State: report.State, App: agentkind.ReadRexName(report.App),
			Title: report.Title, Updated: report.Updated, Owner: report.Owner})
	}
	return statuses, err
}

func matchRexStatus(proc rexProcess, statuses []rexStatus, kind agentkind.Kind) rexStatus {
	driver := harness.Lookup(kind)
	app, program := driver.App(), driver.RexProgram()
	var reports []staffing.StatusReport
	var matching []rexStatus
	for _, status := range statuses {
		if !ownsRexProcess(proc.Foreground, status.Owner, program) || status.App != app {
			continue
		}
		matching = append(matching, status)
		reports = append(reports, statusReport(status))
	}
	if selected := staffing.PreferredStatusReport(reports); selected >= 0 {
		return matching[selected]
	}
	return rexStatus{}
}

func statusReport(status rexStatus) staffing.StatusReport {
	return staffing.StatusReport{Readiness: rexadapter.MemberReadiness(status.status),
		ReportedError: status.status == rexclient.StatusError, Updated: status.Updated}
}

func (r *Rex) blockFor(target name.Target) (rexid.Block, error) {
	a, err := r.placement(target)
	if err != nil {
		return rexid.Block{}, err
	}
	return rexid.ParseBlock(a.BlockID)
}

func (r *Rex) capture(block rexid.Block) (string, error) {
	return r.CaptureBlock(block, "text")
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
	return rexclient.Process(p).Exited()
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
	return rexclient.Escape(r.ctx, r.session.String(), block.String())
}

var errRexLayout = rexclient.ErrScreenChanged
