// Package progress records how far a boot, reprompt, refresh or hire got, so a
// failure can say where it stopped.
package progress

import (
	domainname "github.com/aq2bq/hergy/internal/domain/name"
)

// MemberState records what happened to a member during the operation.
type MemberState uint8

// Member states cover placement, startup and prompt delivery.
const (
	Unmarked MemberState = iota
	NotStarted
	PaneCreated
	StartRequested
	Ready
	PromptRequested
	StartupPromptReceived
	PromptUndelivered
	PromptResent
	Blocked
	MemberStateCount
)

// MemberReading is one member's placement and progress.
type MemberReading struct {
	Name  string
	Pane  domainname.PaneID
	State MemberState
}

// Reading holds a snapshot in the order the operation visits its members.
type Reading struct {
	Stage   Step
	TabID   string
	Members []MemberReading
}

// Progress is the running state of one operation.
type Progress struct {
	Stage  Step
	TabID  string
	Panes  map[string]domainname.PaneID
	States map[string]MemberState
	order  []string
}

// Start begins a progress record for the given member names.
func Start(names []string) *Progress {
	states := make(map[string]MemberState, len(names))
	for _, name := range names {
		states[name] = NotStarted
	}
	return &Progress{Stage: Step{Stage: Preflight}, Panes: map[string]domainname.PaneID{}, States: states, order: append([]string(nil), names...)}
}

// At moves to a stage.
func (p *Progress) At(stage Step) { p.Stage = stage }

// Place records the pane a member got.
func (p *Progress) Place(name string, pane domainname.PaneID) { p.Panes[name] = pane }

// Mark records a member's state.
func (p *Progress) Mark(name string, state MemberState) { p.States[name] = state }

// Reading returns an independent snapshot for display.
func (p *Progress) Reading() Reading {
	reading := Reading{Stage: p.Stage, TabID: p.TabID, Members: make([]MemberReading, 0, len(p.order))}
	for _, name := range p.order {
		reading.Members = append(reading.Members, MemberReading{Name: name, Pane: p.Panes[name], State: p.States[name]})
	}
	return reading
}

// Stage identifies a step in an operation's progress.
type Stage uint8

// Stages follow the work visible to the person running the operation.
const (
	Preflight Stage = iota + 1
	CreatingPanes
	CreatingTab
	ClosingMembers
	CheckingMember
	RecheckingMember
	StartingMember
	SubmittingPrompt
	AwaitingAnswer
)

// Step identifies a stage and, for member steps, its subject.
type Step struct {
	Stage  Stage
	Member string
}
