// Package terminal defines what a team operation needs from its terminal.
// A driver is scoped to one operation, including its cancellation context.
package terminal

import (
	"errors"
	"time"

	"github.com/aq2bq/hergy/internal/definition"
	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
)

// Inventory keeps partial reads possible: a failed agent list does not mean
// the team tab or its named panes have gone away.
type Inventory interface {
	Tabs() ([]Tab, error)
	Panes() ([]Pane, error)
	LiveAgents() ([]Agent, error)
}

// Sessions is all that recording a start or a close requires. A watcher
// already has a batch of Agent observations and needs no second lookup.
type Sessions interface {
	Lookup(name.Target) (Agent, error)
	IntegrationOutdated(kind string) bool
}

// RetainedSessions offers references bound by a hook even after the process exits.
type RetainedSessions interface {
	RetainedSession(name.Target) (Agent, error)
}

// TurnEnd tells the watcher which evidence can close a turn.
type TurnEnd uint8

// Completion evidence varies by driver.
const (
	HookOnly TurnEnd = iota
	HookOrObservedStop
)

// Watcher separates a single question from confirmed delivery. Neither a
// working transition nor a screen read reports the end of a turn.
type Watcher interface {
	Sessions
	TurnEnd() TurnEnd
	ReadRecent(name.Target, int) (string, error)
	PromptWait(name.Target, i18n.AgentText, int) error
	ConfirmPrompt(name.Target, i18n.AgentText) error
}

// WatchStrip gives direct-exec terminals the command at block creation.
type WatchStrip struct {
	Name    name.PaneName
	Command []string
	Cwd     string
	Env     map[string]string
	Share   float64 // share kept by the members
}

// Layout supplies the complete start at placement time. Herdr prepares a
// shell, Rex creates a direct-exec block. Begin waits for input readiness.
type Layout interface {
	CurrentWorkspace() (string, error)
	Workspace(id string) (Workspace, error)
	OpenTab(workspace, label string, first *definition.Start, onTab func(string)) (name.PaneID, error)
	SplitMember(from name.PaneID, direction string, member *definition.Start) (name.PaneID, error)
	Rename(name.PaneID, name.PaneLabel) error
	StartWatcher(root name.PaneID, strip WatchStrip, placed func(name.PaneID)) error
	PaneRows(name.PaneID) (int, error)
	Resize(name.PaneID, string, float64) (bool, error)
	ClosePane(name.PaneID) error
	CloseTab(string) error
}

// Refresh must not infer vacancy from raw PIDs. Replacing a direct-exec
// block can give the member a different pane ID even in the same layout.
type Refresh interface {
	FindPane(name.Target) (name.PaneID, error)
	Vacant(name.PaneID) (bool, error)
	Release(name.PaneID, name.HerdrName) error
	Replacement(name.PaneID, *definition.Start) (name.PaneID, error)
}

// DirectRefresh replaces a block whose position would otherwise disappear on close.
type DirectRefresh interface {
	ReplaceBlock(name.PaneID, *definition.Start, bool) (name.PaneID, error)
}

// BootReads is the part of a driver available before a team has a run record.
type BootReads interface {
	Verify(mode string) error
	CurrentWorkspace() (string, error)
	Workspace(id string) (Workspace, error)
	LiveAgentNames() ([]string, error)
}

// Driver exposes the operations on a terminal bound to a team.
type Driver interface {
	Inventory
	Watcher
	Layout
	Refresh
	BootReads
	Begin(*definition.Start, name.PaneID, int) error
	Bootstrap(name.Target, i18n.AgentText, func() time.Time, func(time.Duration) error) error
	Prompt(name.Target, i18n.AgentText) error
	Read(name.Target) (string, error)
	Focus(name.Target) error
	Interrupt(name.Target) error
}

// Failure classifies only outcomes that change the caller's next action.
// Keep the original diagnostic and cause, including context cancellation.
type Failure struct {
	Kind  FailureKind
	Cause error
}

// FailureKind identifies outcomes that change the operation’s next action.
type FailureKind uint8

// Failures with distinct recovery paths.
const (
	Gone FailureKind = iota + 1 // authoritative absence, never a read failure
	StartupQuestion
	Unconfirmed
	NotReady // input was refused before submission
)

func (e *Failure) Error() string { return e.Cause.Error() }
func (e *Failure) Unwrap() error { return e.Cause }

// Is reports whether the driver classified an error as kind.
func Is(err error, kind FailureKind) bool {
	f, ok := errors.AsType[*Failure](err)
	return ok && f.Kind == kind
}
