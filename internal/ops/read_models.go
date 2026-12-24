package ops

import "github.com/aq2bq/hergy/internal/display"

// HQError is the display reading used by the operation entry points.
type HQError = display.HQError

// HQProjects is the display reading used by the operation entry points.
type HQProjects = display.HQProjects

// HQProject is the display reading used by the operation entry points.
type HQProject = display.HQProject

// HQGlobal is the display reading used by the operation entry points.
type HQGlobal = display.HQGlobal

// HQRef is the display reading used by the operation entry points.
type HQRef = display.HQRef

// HQRunning is the display reading used by the operation entry points.
type HQRunning = display.HQRunning

// HQRunningTeam is the display reading used by the operation entry points.
type HQRunningTeam = display.HQRunningTeam

// HQWorkspace is the display reading used by the operation entry points.
type HQWorkspace = display.HQWorkspace

// HQTab is the display reading used by the operation entry points.
type HQTab = display.HQTab

// HQMember is the display reading used by the operation entry points.
type HQMember = display.HQMember

// HQWorker is the display reading used by the operation entry points.
type HQWorker = display.HQWorker

// HQWorkspaces is the display reading used by the operation entry points.
type HQWorkspaces = display.HQWorkspaces

// HQLaunchOptions is the display reading used by the operation entry points.
type HQLaunchOptions = display.HQLaunchOptions

// HQLaunchProject is the display reading used by the operation entry points.
type HQLaunchProject = display.HQLaunchProject

// HQClash is the display reading used by the operation entry points.
type HQClash = display.HQClash

// HQWorkspaceChoice is the display reading used by the operation entry points.
type HQWorkspaceChoice = display.HQWorkspaceChoice

// HQLaunchIn is the display reading used by the operation entry points.
type HQLaunchIn = display.HQLaunchIn

// HQWorkspaceIn is the display reading used by the operation entry points.
type HQWorkspaceIn = display.HQWorkspaceIn

// HQLaunch is the display reading used by the operation entry points.
type HQLaunch = display.HQLaunch

// HQLaunchStep is the display reading used by the operation entry points.
type HQLaunchStep = display.HQLaunchStep

// HQWaiting is the display reading used by the operation entry points.
type HQWaiting = display.HQWaiting

// HQDown is the display reading used by the operation entry points.
type HQDown = display.HQDown

// HQLeftovers is the display reading used by the operation entry points.
type HQLeftovers = display.HQLeftovers

// HQWorktree is the display reading used by the operation entry points.
type HQWorktree = display.HQWorktree

// HQClosed is the display reading used by the operation entry points.
type HQClosed = display.HQClosed

// ActivityList is the display reading used by the operation entry points.
type ActivityList = display.ActivityList

// ActivityItem is the display reading used by the operation entry points.
type ActivityItem = display.ActivityItem

// ActivitySpace is the display reading used by the operation entry points.
type ActivitySpace = display.ActivitySpace

// ActivitySummary is the display reading used by the operation entry points.
type ActivitySummary = display.ActivitySummary

// ActivityTurn is the display reading used by the operation entry points.
type ActivityTurn = display.ActivityTurn

// ActivitySince is the display reading used by the operation entry points.
type ActivitySince = display.ActivitySince

// ActivityNote is the display reading used by the operation entry points.
type ActivityNote = display.ActivityNote

// ActivityDoc is the display reading used by the operation entry points.
type ActivityDoc = display.ActivityDoc

// ActivityNode is the display reading used by the operation entry points.
type ActivityNode = display.ActivityNode

// PromptRun is the display reading used by the operation entry points.
type PromptRun = display.PromptRun

// RecordedPrompt is the display reading used by the operation entry points.
type RecordedPrompt = display.RecordedPrompt

// PromptHistory is the display reading used by the operation entry points.
type PromptHistory = display.PromptHistory

// Actions identify the operation whose progress is being read.
const (
	ActionLaunch  = display.ActionLaunch
	ActionRefresh = display.ActionRefresh
	ActionApply   = display.ActionApply
)
