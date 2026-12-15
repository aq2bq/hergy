package place

import "strings"

// StartDestination is where a team will start. Nil selects the calling terminal.
type StartDestination interface{ startDestination() }

// RexSession is a new session on this machine or another server known to Rex.
type RexSession struct{ label, server string }

func (RexSession) startDestination() {}

// Label is the exact session label to create.
func (s RexSession) Label() string { return s.label }

// Server is the optional host known to Rex.
func (s RexSession) Server() string { return s.server }

// NewRexSession requires a session label before it can carry a server.
func NewRexSession(label, server string) RexSession {
	label = strings.TrimSpace(label)
	if label == "" {
		return RexSession{}
	}
	return RexSession{label: label, server: strings.TrimSpace(server)}
}

// NewHerdrWorkspace selects a workspace to create by label.
type NewHerdrWorkspace string

func (NewHerdrWorkspace) startDestination() {}

// ExistingHerdrWorkspace selects a workspace by ID for the headquarters.
type ExistingHerdrWorkspace string

func (ExistingHerdrWorkspace) startDestination() {}
