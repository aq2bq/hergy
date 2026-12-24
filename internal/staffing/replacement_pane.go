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
