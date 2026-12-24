package staffing

import "errors"

// ErrReplacementOwnPane identifies a replacement refused at request time.
var ErrReplacementOwnPane = errors.New("replacement targets the caller's pane")

// ReplacementRefusal identifies a pane that refresh or apply cannot replace.
type ReplacementRefusal uint8

// Replacement outcomes distinguish a protected caller from an occupied pane.
const (
	ReplacementAllowed ReplacementRefusal = iota
	ReplacementOwnPane
	ReplacementBusyPane
)

// CheckReplacementPane protects the caller and panes occupied by other programs.
func CheckReplacementPane(pane, caller PaneRef, occupied bool) ReplacementRefusal {
	switch {
	case caller != "" && caller == pane:
		return ReplacementOwnPane
	case occupied:
		return ReplacementBusyPane
	default:
		return ReplacementAllowed
	}
}

// LiveReplacementDecision records whether an observed agent can be replaced.
type LiveReplacementDecision uint8

// A live replacement requires the requested agent to be present and stopped.
const (
	LiveReplacementAllowed LiveReplacementDecision = iota
	ReplacementWrongMember
	ReplacementAgentNotReady
)

// CheckLiveReplacement checks the witnessed member and whether it is stopped.
func CheckLiveReplacement(expected, observed string, readiness MemberReadiness) LiveReplacementDecision {
	if expected != observed {
		return ReplacementWrongMember
	}
	if !readiness.AllowsApply() {
		return ReplacementAgentNotReady
	}
	return LiveReplacementAllowed
}
