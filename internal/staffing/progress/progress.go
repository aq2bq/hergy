// Package progress records how far a boot, reprompt, refresh or hire got, so a
// failure can say where it stopped.
package progress

import (
	domainname "github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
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
	Stage, TabID string
	Members      []MemberReading
}

// Progress is the running state of one operation.
type Progress struct {
	Stage  string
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
	return &Progress{Stage: i18n.T("progress.stage.preflight"), Panes: map[string]domainname.PaneID{}, States: states, order: append([]string(nil), names...)}
}

// At moves to a stage.
func (p *Progress) At(stage string) { p.Stage = stage }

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
