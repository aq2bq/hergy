// Package hqprogress keeps operation progress for the headquarters UI.
package hqprogress

import domainplace "github.com/aq2bq/hergy/internal/domain/place"

// Workspace is one Rex workspace: its id, its label, and the team instance that is in
// it (one team instance to a workspace, d-73fc).
type Workspace struct {
	ID              string              `json:"id"`
	Label           string              `json:"label"`
	Focused         bool                `json:"focused,omitempty"`
	Instance        string              `json:"team,omitempty"`
	InstanceProject domainplace.Project `json:"team_project,omitzero"`
	LastInstance    string              `json:"last_team,omitempty"`
}

// Tab is one team instance's tab.
type Tab struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// Launch is one start, as it is now.
type Launch struct {
	ID          string              `json:"id"`
	Action      string              `json:"action"`
	Instance    string              `json:"team"`
	Template    string              `json:"definition"`
	Place       string              `json:"place"`
	Project     domainplace.Project `json:"project"`
	ProjectName string              `json:"project_name"`
	Workspace   Workspace           `json:"workspace"`
	Tab         Tab                 `json:"tab"`
	Phase       string              `json:"phase"`
	Steps       []Step              `json:"steps"`
	Waiting     *Waiting            `json:"waiting"`
	Error       string              `json:"error"`
	// Members are the members a refresh starts, by short name: empty for a start,
	// whose members the start sheet reads from the template.
	Members []string `json:"members,omitempty"`
}

// Step is one line of the start's progress.
type Step struct {
	At   string `json:"at"`
	Kind string `json:"kind"`
	Text string `json:"text"`
}

// Waiting is where a person answers the question an agent asks while it starts
// (d-d589).
type Waiting struct {
	Member    string `json:"member"`
	Agent     string `json:"agent"`
	Workspace string `json:"workspace"`
	Tab       string `json:"tab"`
	Pane      string `json:"pane"`
	Command   string `json:"command"`
}
