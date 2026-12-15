package host

import (
	"context"
	"errors"
	"time"

	"github.com/aq2bq/hergy/internal/definition"
	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/ops/internal/runningstate"
	"github.com/aq2bq/hergy/internal/ops/internal/terminal"
	"github.com/aq2bq/hergy/internal/ops/internal/terminal/rexid"
)

// rex is the proposed adapter, not yet connected to the CLI. Only up
// resolves caller. All subsequent operations use the recorded session.
type rex struct {
	ctx        context.Context
	caller     rexid.Block
	team       name.TeamName
	generation runningstate.Generation
	session    rexid.Session
}

// bind runs before the first program is placed. Its hook can therefore
// carry the same generation even if it fires before Begin returns.
func (r *rex) bind(team name.TeamName, gen runningstate.Generation, session rexid.Session) {
	r.team, r.generation, r.session = team, gen, session
}

var _ terminal.Driver = (*rex)(nil)

func (*rex) TurnEnd() terminal.TurnEnd { return terminal.HookOnly }

func (*rex) Verify(mode string) error { return errors.ErrUnsupported }
func (r *rex) CurrentWorkspace() (string, error) {
	if r.generation.String() != "" {
		return r.session.String(), nil
	}
	panic("todo: target.resolve caller")
}
func (*rex) Workspace(id string) (terminal.Workspace, error) { panic("todo: session.view") }
func (*rex) Tabs() ([]terminal.Tab, error)                   { panic("todo: session.view windows") }
func (*rex) Panes() ([]terminal.Pane, error)                 { panic("todo: session.view blocks") }
func (*rex) LiveAgents() ([]terminal.Agent, error)           { panic("todo: process and program_status") }
func (*rex) LiveAgentNames() ([]string, error)               { panic("todo: names in use") }
func (*rex) Lookup(name.Target) (terminal.Agent, error)      { panic("todo: resolve owned block and owner") }
func (*rex) FindPane(name.Target) (name.PaneID, error)       { panic("todo: exact member label") }
func (*rex) IntegrationOutdated(string) bool                 { return false }

func (*rex) OpenTab(workspace, label string, first *definition.Start, onTab func(string)) (name.PaneID, error) {
	panic("todo: session.new_window with root program")
}
func (*rex) SplitMember(from name.PaneID, direction string, member *definition.Start) (name.PaneID, error) {
	panic("todo: session.new_split with program")
}
func (*rex) Rename(name.PaneID, name.PaneLabel) error { panic("todo: session.set_block_label") }
func (*rex) StartWatcher(root name.PaneID, strip terminal.WatchStrip, placed func(name.PaneID)) error {
	panic("todo: session.new_split with turns command")
}
func (*rex) PaneRows(name.PaneID) (int, error)                 { panic("todo: terminal.size") }
func (*rex) Resize(name.PaneID, string, float64) (bool, error) { panic("todo: session.resize_pane") }
func (*rex) ClosePane(name.PaneID) error                       { panic("todo: block.close") }
func (*rex) CloseTab(string) error                             { panic("todo: session.close_window after ownership check") }

func (*rex) Begin(*definition.Start, name.PaneID, int) error {
	panic("todo: wait for readiness or report startup question")
}
func (*rex) Vacant(name.PaneID) (bool, error) { panic("todo: process and last_exit") }
func (*rex) Release(name.PaneID, name.HerdrName) error {
	panic("todo: release only the verified block")
}
func (*rex) Replacement(name.PaneID, *definition.Start) (name.PaneID, error) {
	panic("todo: replace an exited block and return its successor")
}

func (*rex) Read(name.Target) (string, error)            { panic("todo: terminal.format screen") }
func (*rex) ReadRecent(name.Target, int) (string, error) { panic("todo: terminal.format scrollback") }
func (*rex) Focus(name.Target) error                     { panic("todo: session.focus_block") }
func (*rex) Interrupt(name.Target) error                 { panic("todo: block.event escape") }
func (*rex) Prompt(name.Target, i18n.AgentText) error    { panic("todo: one paste and enter") }
func (*rex) PromptWait(name.Target, i18n.AgentText, int) error {
	panic("todo: subscribe before input and require a new working event")
}
func (*rex) ConfirmPrompt(name.Target, i18n.AgentText) error {
	panic("todo: confirmed handoff")
}
func (*rex) Bootstrap(name.Target, i18n.AgentText, func() time.Time, func(time.Duration) error) error {
	panic("todo: confirm bootstrap, distinguish unconfirmed from transport failure")
}
