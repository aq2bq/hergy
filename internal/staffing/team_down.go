package staffing

import "github.com/aq2bq/hergy/internal/domain/name"

// DownPlacement is an observed placement from a launch's owned pane inventory.
type DownPlacement struct {
	Name name.Seen
	Pane PaneRef
	Tab  string
}

// TeamDownObservation holds placements in Rex read order. A second live read
// can supply names for visible panes without changing the original live roster.
type TeamDownObservation struct {
	Live, Visible, LiveAtPaneRead []DownPlacement
	WorkerTabs, PaneTabs          map[string]name.Seen
}

// PaneClose is a pane to close and the details needed to report the close.
type PaneClose struct {
	Name            name.Seen
	Pane            PaneRef
	Worker, Stopped bool
}

// TeamDownPlan orders closes, holding the caller back until after name release.
type TeamDownPlan struct {
	Missing []name.Seen
	Panes   []PaneClose
	Caller  *PaneClose
}

// PlanTeamDown plans closes from observations of owned launch panes. Explicit
// members come first, then live workers, then the remaining visible panes.
func PlanTeamDown(team name.Seen, members []name.Seen, observed TeamDownObservation, caller PaneRef) TeamDownPlan {
	named := downPanesInReportOrder(team, observed)
	visible := make(map[PaneRef]bool, len(named))
	namedByName := make(map[name.Seen]PaneRef, len(named))
	for _, close := range named {
		visible[close.Pane] = true
		if _, known := namedByName[close.Name]; !known {
			namedByName[close.Name] = close.Pane
		}
	}

	var workers []PaneClose
	liveByName := make(map[name.Seen]PaneRef)
	for _, placement := range observed.Live {
		if placement.Name.String() == "" || !visible[placement.Pane] {
			continue
		}
		if _, known := liveByName[placement.Name]; !known {
			liveByName[placement.Name] = placement.Pane
		}
		if placement.Tab != "" && name.IsWorkerTab(observed.WorkerTabs[placement.Tab], team) {
			workers = append(workers, PaneClose{Name: placement.Name, Pane: placement.Pane, Worker: true})
		}
	}

	var plan TeamDownPlan
	seen := make(map[PaneRef]bool)
	add := func(close PaneClose) {
		if seen[close.Pane] {
			return
		}
		seen[close.Pane] = true
		if close.Pane == caller {
			plan.Caller = &close
			return
		}
		plan.Panes = append(plan.Panes, close)
	}
	for _, member := range members {
		pane, live := liveByName[member]
		if pane == "" {
			pane = namedByName[member]
		}
		if pane == "" {
			plan.Missing = append(plan.Missing, member)
			continue
		}
		add(PaneClose{Name: member, Pane: pane, Stopped: !live})
	}
	for _, worker := range workers {
		add(worker)
	}
	for _, pane := range named {
		add(pane)
	}
	return plan
}

func downPanesInReportOrder(team name.Seen, observed TeamDownObservation) []PaneClose {
	liveByPane := make(map[PaneRef]name.Seen)
	for _, placement := range observed.LiveAtPaneRead {
		if placement.Name.String() != "" && placement.Pane != "" {
			if _, known := liveByPane[placement.Pane]; !known {
				liveByPane[placement.Pane] = placement.Name
			}
		}
	}
	var named, remaining []PaneClose
	for _, placement := range observed.Visible {
		tab := observed.PaneTabs[placement.Tab]
		label, live := placement.Name, liveByPane[placement.Pane]
		worker := name.IsWorkerTab(tab, team)
		close := PaneClose{Name: label, Pane: placement.Pane, Worker: worker, Stopped: live.String() == ""}
		// Keep the old reporting order for panes in the team's named tabs.
		// A relabelled tab still holds owned panes, which are reported after them.
		if tab == team || worker {
			if !name.BelongsTo(label, team) {
				label = live
			}
			if name.BelongsTo(label, team) {
				close.Name = label
				named = append(named, close)
				continue
			}
		}
		remaining = append(remaining, close)
	}
	return append(named, remaining...)
}
