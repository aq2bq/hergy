package display

import (
	"github.com/aq2bq/hergy/internal/display/hqprogress"
	domainname "github.com/aq2bq/hergy/internal/domain/name"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
)

// HQError is a refusal from the headquarters reading: the status, the sentence a
// person reads, and, for a start that has to say what else could be done, the
// name hergy suggests and the thing that is in the way.
type HQError struct {
	cause         error // retain the operation RuleID through HTTP presentation
	Status        int
	Text          string
	At            string
	SuggestedName string
}

// HQProjects is GET /api/hq/projects: the current project, the listed ones, the
// launch record's candidates, and the global layer's counts.
type HQProjects struct {
	// RemovedAt is where a delete took the project out (d-2cce). It is a
	// pointer so that the first position (0) is written in the answer: a plain
	// int with omitempty would drop it and the screen could not put the project
	// back at the head of the list.
	RemovedAt *int   `json:"removed_at,omitempty"`
	Config    string `json:"config"`
	// Mode is "listed" (config.yaml names projects:) or "current" (it does not,
	// and serve shows the project it was started in, as it always did).
	Mode     string      `json:"mode"`
	Current  HQProject   `json:"current"`
	Projects []HQProject `json:"projects"`
	Global   HQGlobal    `json:"global"`
}

// HQProject is one project the headquarters knows: where it is, what it is
// called, and what it holds. Path is the identity (d-73fc); Name is what a person
// reads, with the parent added only when two names would look alike.
type HQProject struct {
	Path          domainplace.Project   `json:"path"`
	Name          string                `json:"name"`
	Display       string                `json:"display"`
	Listed        bool                  `json:"listed"`
	Current       bool                  `json:"current"`
	Exists        bool                  `json:"exists"`
	HasHergy      bool                  `json:"has_hergy"`
	Templates     int                   `json:"definitions"`
	Roles         int                   `json:"roles"`
	Profiles      int                   `json:"profiles"`
	Running       int                   `json:"running"`
	LastLaunch    string                `json:"last_launch,omitempty"`
	LastWorkspace *hqprogress.Workspace `json:"last_workspace,omitempty"`
	// Source says why a project is here without being listed: "launch" is the
	// machine's launch record, "current" is the project serve was started in.
	Source string `json:"source,omitempty"`
}

// HQGlobal is the global layer's own counts: shown once, after every project.
type HQGlobal struct {
	Path      string `json:"path"`
	Display   string `json:"display"`
	Templates int    `json:"definitions"`
	Roles     int    `json:"roles"`
	Profiles  int    `json:"profiles"`
}

// HQRef is one project as a group names it, and as the workspace and launch
// answers name the project a team instance belongs to.
type HQRef struct {
	Path    domainplace.Project `json:"path"`
	Name    string              `json:"name"`
	Display string              `json:"display"`
}

// HQRunning is GET /api/hq/running: the running team instances of the listed projects,
// read from the same activity reading the activity screen uses.
type HQRunning struct {
	Rex       ActivityNote        `json:"rex"`
	Instances []HQRunningInstance `json:"teams"`
}

// HQRunningInstance is one running team instance with the project and workspace it runs in.
type HQRunningInstance struct {
	Instance     domainname.InstanceRef `json:"team"`
	Template     string                 `json:"definition"`
	Place        string                 `json:"place"`
	Project      domainplace.Project    `json:"project"`
	ProjectName  string                 `json:"project_name"`
	Workspace    hqprogress.Workspace   `json:"workspace"`
	Tab          hqprogress.Tab         `json:"tab"`
	Starting     bool                   `json:"starting"`
	Launch       string                 `json:"launch,omitempty"`
	Members      []HQMember             `json:"members"`
	Workers      []HQWorker             `json:"workers"`
	Waiting      []string               `json:"waiting"`
	ReplyTargets []ActivityReplyTarget  `json:"reply_targets,omitempty"`
	// NotUp is the members the template has that no agent of the team instance is live
	// for, by short name: the ones a screen offers 起動 for (r-5d1a).
	NotUp []string `json:"not_up"`
	// Error is why the template cannot be built, in the words hergy status uses
	// (2.2). A template that does not build has no member to offer 起動 for, so
	// a screen shows this sentence instead of leaving the column silent (r-fc16).
	Error string `json:"error,omitempty"`
}

// HQMember is one member of a running team: its short name, the name Rex knows
// it by, whether an agent is live there, and its state.
type HQMember struct {
	Name  string `json:"name"`
	Agent string `json:"agent"`
	Live  bool   `json:"live"`
	State string `json:"state"`
}

// HQWorker is one worker tab.
type HQWorker struct {
	Name string `json:"name"`
	Tab  string `json:"tab"`
	Live bool   `json:"live"`
}

// HQWorkspaces is GET /api/hq/workspaces.
type HQWorkspaces struct {
	Workspaces []hqprogress.Workspace `json:"workspaces"`
}

// HQLaunchOptions is GET /api/hq/launch/options: everything the start sheet
// draws, with the workspace order of spec 5 章 and the name hygy suggests when
// the template's name is taken.
type HQLaunchOptions struct {
	Template         string                `json:"definition"`
	Description      string                `json:"description"`
	Place            string                `json:"place"`
	Project          *HQRef                `json:"project,omitempty"`
	Members          []HQMember            `json:"members"`
	Projects         []HQLaunchProject     `json:"projects,omitempty"`
	Clash            []HQClash             `json:"clash"`
	SuggestedName    string                `json:"suggested_name"`
	LastWorkspace    *hqprogress.Workspace `json:"last_workspace,omitempty"`
	NewWorkspaceName string                `json:"new_workspace_name"`
	Workspaces       []HQWorkspaceChoice   `json:"workspaces"`
}

// HQLaunchProject is one project a global template can be started in. A
// project that defines the same name itself cannot be chosen (spec 5 章).
type HQLaunchProject struct {
	Path      domainplace.Project `json:"path"`
	Name      string              `json:"name"`
	Available bool                `json:"available"`
	Reason    string              `json:"reason"`
}

// HQClash is a running team instance already using the template's name.
type HQClash struct {
	Instance string              `json:"team"`
	Project  domainplace.Project `json:"project"`
}

// HQWorkspaceChoice is one workspace in the start sheet: why it is where it is in
// the order, and whether it can be chosen.
type HQWorkspaceChoice struct {
	hqprogress.Workspace
	Selectable bool   `json:"selectable"`
	Why        string `json:"why"`
}

// HQLaunchIn is POST /api/hq/launch's body.
type HQLaunchIn struct {
	Project   domainplace.Input     `json:"project"`
	Template  string                `json:"definition"`
	Place     domainplace.Selection `json:"place"`
	Name      string                `json:"name"`
	Workspace HQWorkspaceIn         `json:"workspace"`
}

// HQWorkspaceIn is the workspace a start asks for: one that is there, or one to
// make with this label.
type HQWorkspaceIn struct {
	ID  string `json:"id"`
	New string `json:"new"`
}

// HQDown is POST /api/hq/stop's answer.
type HQDown struct {
	Instance  string               `json:"team"`
	Template  string               `json:"definition,omitempty"`
	Project   domainplace.Project  `json:"project"`
	Workspace hqprogress.Workspace `json:"workspace"`
	Closed    HQClosed             `json:"closed"`
	StoppedAt string               `json:"stopped_at"`
	// Leftovers is what the closed panes left in git, for the stop sheet's result
	// (r-b65e).
	Leftovers HQLeftovers `json:"leftovers"`
}

// HQLeftovers is what a stopped team instance left in git: the worktrees that came while
// it ran (other than the project's own root), and the project's stash count.
type HQLeftovers struct {
	Worktrees []HQWorktree `json:"worktrees"`
	Stashes   int          `json:"stashes"`
}

// HQWorktree is one worktree of the stopped team instance's project that came while the
// team instance ran, with what removing it would lose.
type HQWorktree struct {
	Path   domainplace.Project `json:"path"`
	Branch string              `json:"branch"`
	Dirty  bool                `json:"dirty"`
	Ahead  int                 `json:"ahead"`
	Base   string              `json:"base"`
	// PaneCwd says a closed pane's working directory was this worktree (d-970c).
	PaneCwd bool `json:"pane_cwd"`
}

// HQClosed is how many members and workers a stop put away.
type HQClosed struct {
	Members int `json:"members"`
	Workers int `json:"workers"`
}

// ActivityList is GET /api/activity's answer.
type ActivityList struct {
	Items   []ActivityItem `json:"items"`
	Running int            `json:"running"`
	Waiting int            `json:"waiting"`
	Rex     ActivityNote   `json:"rex"`
}

// ActivityItem is one running team instance tile in the list.
type ActivityItem struct {
	Name    string          `json:"name"`
	Summary ActivitySummary `json:"summary"`
	// Error is why this team instance's template cannot be read, as hergy status
	// writes it (2.2). Empty when it reads.
	Error string `json:"error"`
	// Place is where the team instance's launch template was read: project or global.
	Place string `json:"place"`
	// Project is the listed project the team instance belongs to, and ProjectName is
	// what a person reads beside it (d-73fc). Workspace is the Rex workspace
	// its tab stands in.
	Project     domainplace.Project `json:"project"`
	ProjectName string              `json:"project_name"`
	Workspace   ActivitySpace       `json:"workspace"`
}

// ActivitySpace is one Rex workspace as the activity names it.
type ActivitySpace struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// ActivitySummary is the tile's template, state and how long that state has
// lasted.
type ActivitySummary struct {
	// Template is the team template the team instance was booted from, which the row
	// writes under the team instance's name when the two differ (2.2).
	Template string `json:"definition"`
	// State is the vocabulary ID for the team instance state.
	State string `json:"state"`
	// BoardRank is Turn-taking's ordering priority for the activity cards.
	BoardRank int `json:"board_rank"`
	// Since is how long the tile has been in this state, and when it began. It is
	// left out for a working team instance and for one with no live agent (2.2).
	Since *ActivitySince `json:"since,omitempty"`
	// Turn is who holds the turn, as hergy's watcher keeps it (r-bc26). It is
	// left out for a team instance the watcher has not seen.
	Turn      *ActivityTurn `json:"turn,omitempty"`
	StallHint bool          `json:"stall_hint,omitempty"`
}

// ActivityTurn is the turn's holder as the tile writes it: a member's or
// worker's short name or "human", who handed it to them, and, when hergy handed
// it to the human, why (silent, undelivered, no-edge; empty along an edge).
type ActivityTurn struct {
	Holder string `json:"holder"`
	From   string `json:"from"`
	Why    string `json:"why"`
	// Text is the line the tile prints, in the server's words.
	Text string `json:"text"`
}

// ActivitySince records when the state began and how long it has lasted.
type ActivitySince struct {
	Seconds int64 `json:"seconds"`
	At      int64 `json:"at"`
	Lower   bool  `json:"lower"`
}

// ActivityNote is one reader that could not be read: whether it could, and the
// sentence a person reads when it could not.
type ActivityNote struct {
	OK   bool   `json:"ok"`
	Text string `json:"text"`
}

// ActivityDoc is GET /api/activity/{team instance}'s members and workers for its tile.
type ActivityDoc struct {
	// Nodes are the template's members with their live state, the one waiting
	// for the human first and, within one state, the one that stopped last
	// first.
	Nodes []ActivityNode `json:"nodes"`
	// Hired are the team instance's workers, in the same order.
	Hired []ActivityNode `json:"hired"`
	// Question is the confirmation line from the main member's pane the waiting row shows.
	// Empty when the member has no pane or no readable text.
	Question       string                `json:"question"`
	ReplyTargets   []ActivityReplyTarget `json:"reply_targets,omitempty"`
	LastActivityAt *int64                `json:"last_activity_at,omitempty"`
}

// ActivityReplyTarget is one response row and its previously selected pane.
type ActivityReplyTarget struct {
	Name     string `json:"name"`
	Agent    string `json:"agent"`
	Pane     string `json:"pane"`
	Kind     string `json:"kind"`
	Question string `json:"question"`
}

// ActivityNode is one member or one worker of the right-hand column: the name,
// the agent, its state, and the moment that state began (2.5).
type ActivityNode struct {
	// Question is this member’s question or recognized approval block, not terminal history.
	Question string `json:"question,omitempty"`
	// Name is the member's short name, and a worker's name with the team instance's own
	// prefix taken off ("deps" for the agent "core-deps", X1).
	Name string `json:"name"`
	// Agent is the agent's name as Rex knows it, for the row's own mark of
	// the member the line is about.
	Agent domainname.Seen `json:"agent"`
	// State is the vocabulary ID for the member or worker state.
	State string `json:"state"`
	// At is the start as Unix milliseconds, or null when unknown.
	At *int64 `json:"at"`
	// Lower means the state began on or before At.
	Lower bool `json:"lower"`
	// Doing is what the agent's terminal says it is doing, exactly as Rex
	// strips its own marks from the title (d-b4b9). It is shown whatever the
	// state, and left out when the title is empty.
	Doing string `json:"doing,omitempty"`
	// From is the short name of the member that hired this worker, read from the
	// current run state (d-b4b9). Empty for an unregistered worker,
	// and always empty for a member.
	From string `json:"from,omitempty"`
}

// PromptRun identifies a live instance and its execution project.
type PromptRun struct {
	Instance domainname.InstanceRef `json:"team"`
	Project  domainplace.Project    `json:"project"`
}

// RecordedPrompt is the exact blob body, without a sending preamble.
type RecordedPrompt struct {
	Text    string `json:"text"`
	Command string `json:"command"`
	Time    string `json:"time"`
}

// PromptHistory distinguishes absent, unreadable and recorded histories.
type PromptHistory struct {
	Runs     []PromptRun     `json:"runs"`
	Selected *PromptRun      `json:"selected"`
	Status   string          `json:"status"`
	Reason   string          `json:"reason"`
	Recorded *RecordedPrompt `json:"recorded"`
}

func (e *HQError) Error() string { return e.Text }
func (e *HQError) Unwrap() error { return e.cause }

// Actions identify the operation whose progress is being read.
const (
	ActionLaunch  = "launch"
	ActionRefresh = "refresh"
	ActionApply   = "apply"
)
