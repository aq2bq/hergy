package rexadapter

import (
	"github.com/aq2bq/hergy/internal/rexclient"
	"github.com/aq2bq/hergy/internal/staffing"
)

// PaneWindow returns the observed window of a Rex block, or an empty string if
// the block is absent. Rex block IDs are stable across moves and renames.
func PaneWindow(view rexclient.SessionView, pane staffing.PaneRef) string {
	for _, window := range view.Windows {
		for _, layer := range window.Layers {
			for _, block := range layer.Blocks {
				if block.ID == string(pane) {
					return window.ID
				}
			}
		}
	}
	return ""
}

// HasInvocation reports whether the session still shows the registered block.
func HasInvocation(view rexclient.SessionView, recorded staffing.Invocation) bool {
	return PaneWindow(view, recorded.Pane) != ""
}

// VisibleInvocations matches the saved invocations against one Rex view.
func VisibleInvocations(view rexclient.SessionView, recorded []staffing.Invocation) []staffing.Invocation {
	var visible []staffing.Invocation
	for _, invocation := range recorded {
		if window := PaneWindow(view, invocation.Pane); window != "" {
			invocation.Window = window
			visible = append(visible, invocation)
		}
	}
	return visible
}

// FindPlacement finds a current invocation by label or pane before any effect.
func FindPlacement(view rexclient.SessionView, launch *staffing.Launch, target string) (staffing.Invocation, bool) {
	for _, invocation := range launch.Invocations() {
		if invocation.Label != target && string(invocation.Pane) != target {
			continue
		}
		if window := PaneWindow(view, invocation.Pane); window != "" {
			invocation.Window = window
			return invocation, true
		}
	}
	return staffing.Invocation{}, false
}
