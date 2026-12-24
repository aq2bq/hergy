package rexadapter

import (
	"sort"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
)

// WorkerNames is the Rex names of one team's workers, by their tabs.
func WorkerNames(tabs []TeamTab, teamName domainname.Seen) []domainname.Seen {
	var out []domainname.Seen
	for _, tab := range tabs {
		if worker, ok := tab.Label.WorkerIn(teamName); ok {
			out = append(out, worker.Agent())
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].String() < out[j].String() })
	return out
}

// TeamPaneDirs is where the panes of one team stood: every named pane in the
// tab labelled with the team's name and in the worker tabs hergy made for it.
// It is read before the panes close, so the worktrees are known afterwards
// (r-b65e).
func TeamPaneDirs(tabs []TeamTab, name domainname.Seen) []domainplace.Seen {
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
func WorkerPaneDirs(tabs []TeamTab, label domainname.Seen) []domainplace.Seen {
	for _, tab := range tabs {
		if tab.Label == label {
			return append([]domainplace.Seen(nil), tab.PaneDirs...)
		}
	}
	return nil
}
