package launcher

import (
	"time"

	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter"
)

// StartWorkspace is the read-only workspace used for preflight before reserving a launch.
type StartWorkspace interface {
	SessionID() string
	Workspace(string) (rexadapter.Workspace, error)
	PaneLabels() ([]string, error)
}

// PaneTerminal is the set of Rex effects used to inspect, focus, and close panes.
type PaneTerminal interface {
	rexadapter.Sessions
	Tabs() ([]rexadapter.Tab, error)
	Panes() ([]rexadapter.Pane, error)
	DownInventory() (staffing.Down, []rexadapter.Pane, error)
	LiveAgents() ([]rexadapter.Agent, error)
	FindPane(name.Target) (name.PaneID, error)
	Vacant(name.PaneID) (bool, error)
	Focus(name.Target) error
	ClosePane(name.PaneID) error
	CloseTab(string) error
	CloseWorkerDownPane(name.PaneID, staffing.Down) error
	CloseWorkerDownTab(string, staffing.Down) error
}

// Terminal adds the Rex effects for starting agents and submitting prompts.
type Terminal interface {
	PaneTerminal
	SessionID() string
	PaneLabels() ([]string, error)
	PaneRows(name.PaneID) (int, error)

	OpenTab(workspace, label string, member *staffing.MemberStart, hire *staffing.Hire, onTab func(string)) (name.PaneID, error)
	SplitMember(from name.PaneID, direction string, member *staffing.MemberStart) (name.PaneID, error)
	SplitApplyMember(from name.PaneID, direction string, member *staffing.MemberStart) (name.PaneID, error)
	StartWatcher(root name.PaneID, strip rexadapter.WatchStrip, placed func(name.PaneID)) error
	Rename(name.PaneID, name.PaneLabel) error
	Resize(pane name.PaneID, direction string, move float64) (bool, error)
	Begin(name.PaneID, int) error
	ReplaceBlock(pane, caller name.PaneID, member *staffing.MemberStart, live bool) (name.PaneID, error)

	Prompt(name.Target, i18n.AgentText) error
	RewriteMemberInstructions(staffing.PromptInput, func() time.Time) error
	SubmitMemberPrompt(name.Target, staffing.PromptInput, i18n.AgentText, func() time.Time) (rexadapter.PromptSubmission, error)
}
