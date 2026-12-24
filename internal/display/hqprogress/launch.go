// Package hqprogress keeps operation progress for the headquarters UI.
package hqprogress

import domainplace "github.com/aq2bq/hergy/internal/domain/place"

// Workspace is one Rex workspace: its id, its label, and the team that is in
// it (one team to a workspace, d-73fc).
type Workspace struct {
	ID          string
	Label       string
	Focused     bool
	Team        string
	TeamProject domainplace.Project
	LastTeam    string
}

// Tab is one team's tab.
type Tab struct {
	ID    string
	Label string
}

// Launch is one start, as it is now.
type Launch struct {
	ID          string
	Action      string
	Team        string
	Definition  string
	Place       string
	Project     domainplace.Project
	ProjectName string
	Workspace   Workspace
	Tab         Tab
	Phase       string
	Steps       []Step
	Waiting     *Waiting
	Error       string
	// Members are the members a refresh starts, by short name: empty for a start,
	// whose members the start sheet reads from the definition.
	Members []string
}

// Step is one line of the start's progress.
type Step struct {
	At   string
	Kind string
	Text string
}

// Waiting is where a person answers the question an agent asks while it starts
// (d-d589).
type Waiting struct {
	Member    string
	Agent     string
	Workspace string
	Tab       string
	Pane      string
	Command   string
}
