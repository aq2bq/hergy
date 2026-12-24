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
