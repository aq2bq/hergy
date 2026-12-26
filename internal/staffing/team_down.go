package staffing

import "github.com/aq2bq/hergy/internal/domain/name"

// DownPlacement is an observed placement from a launch's owned pane inventory.
type DownPlacement struct {
	Name name.Seen
	Pane PaneRef
	Tab  string
}

// InstanceDownObservation holds placements in Rex read order. A second live read
// can supply names for visible panes without changing the original live roster.
type InstanceDownObservation struct {
	Live, Visible, LiveAtPaneRead []DownPlacement
	PaneTabs                      map[string]name.Seen
	Hires                         map[PaneRef]HireRef
}

// PlannedPaneClose is a pane to close and the details needed to report the close.
type PlannedPaneClose struct {
	Name            name.Seen
	Pane            PaneRef
	Worker, Stopped bool
}

// InstanceDownPlan orders closes, holding the caller back until the other panes disappear.
type InstanceDownPlan struct {
	Missing []name.Seen
	Panes   []PlannedPaneClose
	Caller  *PlannedPaneClose
}

// PlanInstanceDown plans closes from observations of owned launch panes. Explicit
// members come first, then live workers, then the remaining visible panes.
func PlanInstanceDown(teamInstance name.Seen, members []name.Seen, observed InstanceDownObservation, caller PaneRef) InstanceDownPlan {
	named := downPanesInReportOrder(teamInstance, observed)
	visible := make(map[PaneRef]bool, len(named))
	namedByName := make(map[name.Seen]PaneRef, len(named))
	for _, entry := range named {
		visible[entry.Pane] = true
		if _, known := namedByName[entry.Name]; !known {
			namedByName[entry.Name] = entry.Pane
		}
	}

	var workers []PlannedPaneClose
	liveByName := make(map[name.Seen]PaneRef)
	for _, placement := range observed.Live {
		if placement.Name.String() == "" || !visible[placement.Pane] {
			continue
		}
		if _, known := liveByName[placement.Name]; !known {
			liveByName[placement.Name] = placement.Pane
		}
		if _, hired := observed.Hires[placement.Pane]; hired {
			workers = append(workers, PlannedPaneClose{Name: placement.Name, Pane: placement.Pane, Worker: true})
		}
	}

	var plan InstanceDownPlan
	seen := make(map[PaneRef]bool)
	add := func(entry PlannedPaneClose) {
		if seen[entry.Pane] {
			return
		}
		seen[entry.Pane] = true
		_, entry.Worker = observed.Hires[entry.Pane]
		if entry.Pane == caller {
			plan.Caller = &entry
			return
		}
		plan.Panes = append(plan.Panes, entry)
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
		add(PlannedPaneClose{Name: member, Pane: pane, Stopped: !live})
	}
	for _, worker := range workers {
		add(worker)
	}
	for _, pane := range named {
		add(pane)
	}
	return plan
}

func downPanesInReportOrder(teamInstance name.Seen, observed InstanceDownObservation) []PlannedPaneClose {
	liveByPane := make(map[PaneRef]name.Seen)
	for _, placement := range observed.LiveAtPaneRead {
		if placement.Name.String() != "" && placement.Pane != "" {
			if _, known := liveByPane[placement.Pane]; !known {
				liveByPane[placement.Pane] = placement.Name
			}
		}
	}
	var named, remaining []PlannedPaneClose
	for _, placement := range observed.Visible {
		tab := observed.PaneTabs[placement.Tab]
		label, live := placement.Name, liveByPane[placement.Pane]
		_, worker := observed.Hires[placement.Pane]
		entry := PlannedPaneClose{Name: label, Pane: placement.Pane, Worker: worker, Stopped: live.String() == ""}
		// Keep the old reporting order for panes in the team instance's named tabs.
		// A relabelled tab still holds owned panes, which are reported after them.
		if tab == teamInstance || worker {
			if !name.BelongsTo(label, teamInstance) {
				label = live
			}
			if name.BelongsTo(label, teamInstance) {
				entry.Name = label
				named = append(named, entry)
				continue
			}
		}
		remaining = append(remaining, entry)
	}
	return append(named, remaining...)
}

// InstanceDownPhase closes panes and then waits for their disappearance. The first
// phase leaves the caller visible so failures can still be reported.
type InstanceDownPhase struct {
	Panes         []PlannedPaneClose
	Keep          PaneRef
	ClosingCaller bool
}

// ClosePhases keeps the caller until the earlier close is confirmed.
func (p InstanceDownPlan) ClosePhases() []InstanceDownPhase {
	first := InstanceDownPhase{Panes: p.Panes}
	if p.Caller == nil {
		return []InstanceDownPhase{first}
	}
	first.Keep = p.Caller.Pane
	return []InstanceDownPhase{first, {Panes: []PlannedPaneClose{*p.Caller}, ClosingCaller: true}}
}

// LegacyWorkerPanes plans a worker close when there is no saved hire plan.
// A pane's label takes precedence over a live agent name. Other panes in the
// same window protect it from being closed.
func LegacyWorkerPanes(window string, worker name.Seen, panes, agents []DownPlacement) (targets []PlannedPaneClose, hasOtherPane bool) {
	live := make(map[PaneRef]name.Seen, len(agents))
	for _, agent := range agents {
		if agent.Pane != "" && agent.Name.String() != "" && live[agent.Pane].String() == "" {
			live[agent.Pane] = agent.Name
		}
	}
	for _, pane := range panes {
		if pane.Tab != window {
			continue
		}
		owner := pane.Name
		if owner.String() == "" {
			owner = live[pane.Pane]
		}
		if owner != worker {
			hasOtherPane = true
			continue
		}
		targets = append(targets, PlannedPaneClose{Name: worker, Pane: pane.Pane, Worker: true, Stopped: live[pane.Pane].String() == ""})
	}
	return targets, hasOtherPane
}
