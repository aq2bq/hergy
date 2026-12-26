package rexadapter

import (
	"slices"
	"strings"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/staffing"
)

// WorkerNames projects the launch's registered hires for the down report.
func WorkerNames(launch *staffing.Launch) []domainname.Seen {
	if launch == nil {
		return nil
	}
	var out []domainname.Seen
	for _, hire := range launch.Hires() {
		out = append(out, domainname.Observe(hire.Name))
	}
	slices.SortFunc(out, func(a, b domainname.Seen) int { return strings.Compare(a.String(), b.String()) })
	return out
}

// InstancePaneDirs is where the panes of one team instance stood: every named pane in the
// tab labelled with the team instance's name and in the worker tabs hergy made for it.
// It is read before the panes close, so the worktrees are known afterwards
// (r-b65e).
func InstancePaneDirs(tabs []InstanceTab, name domainname.Seen) []domainplace.Seen {
	var dirs []domainplace.Seen
	for _, tab := range tabs {
		if tab.Label.String() != name.String() && !domainname.IsWorkerTab(tab.Label.Observation(), name) {
			continue
		}
		dirs = append(dirs, tab.PaneDirs...)
	}
	return dirs
}

// WorkerPaneDirs is where one worker's pane stood, read before it closes.
func WorkerPaneDirs(tabs []InstanceTab, label domainname.Seen) []domainplace.Seen {
	for _, tab := range tabs {
		if tab.Label == label {
			return append([]domainplace.Seen(nil), tab.PaneDirs...)
		}
	}
	return nil
}
