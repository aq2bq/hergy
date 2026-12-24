// Package progress records how far a boot, reprompt, refresh or hire got, so a
// failure can say where it stopped.
package progress

import (
	"fmt"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
)

// MemberState records what happened to a member during the operation.
type MemberState string

// Member states cover placement, startup and prompt delivery.
const (
	NotStarted            MemberState = "progress.mark.not_started"
	PaneCreated           MemberState = "progress.mark.pane_created"
	StartRequested        MemberState = "progress.mark.start_requested"
	Ready                 MemberState = "progress.mark.ready"
	PromptRequested       MemberState = "progress.mark.prompt_requested"
	StartupPromptReceived MemberState = "progress.mark.bootstrap_submitted"
	PromptUndelivered     MemberState = "progress.mark.bootstrap_undelivered"
	PromptResent          MemberState = "prompt-resent"
	Blocked               MemberState = "progress.mark.blocked"
)

func (s MemberState) text() string {
	// The CLI failure report shows receipt the same way in both cases.
	if s == PromptResent {
		s = StartupPromptReceived
	}
	return i18n.T(string(s))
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

// Report is the failure report, in the order it is printed.
func (p *Progress) Report() []string {
	lines := []string{fmt.Sprintf(i18n.T("progress.stopped"), p.Stage)}
	if p.TabID != "" {
		lines = append(lines, fmt.Sprintf(i18n.T("progress.created_tab"), p.TabID))
	}
	for _, name := range p.order {
		state := p.States[name]
		pane := p.Panes[name]
		if pane == "" {
			pane = "-"
		}
		lines = append(lines, fmt.Sprintf(i18n.T("progress.member"), name, pane, state.text()))
	}
	lines = append(lines,
		i18n.T("progress.kept"),
		i18n.T("progress.inspect"),
	)
	return lines
}
