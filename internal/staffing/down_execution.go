package staffing

import "github.com/aq2bq/hergy/internal/domain/name"

// DownPane identifies one close attempt, including the caller and watcher.
type DownPane struct {
	PlannedPaneClose
	Caller, Watcher bool
}

// CloseAttempt identifies the pane about to be closed or previewed.
func (p PlannedPaneClose) CloseAttempt(teamInstance name.Seen, caller bool) DownPane {
	return DownPane{PlannedPaneClose: p, Caller: caller, Watcher: !p.Worker && p.Name.String() == teamInstance.Watcher().String()}
}

// CloseRequestResult describes the attempt before Rex is observed again.
type CloseRequestResult uint8

// Request results distinguish previews from accepted and refused Rex requests.
const (
	ClosePreviewed CloseRequestResult = iota + 1
	CloseRequestAccepted
	CloseRequestRefused
)

// DownPaneResult records a preview or the outcome of a close request.
type DownPaneResult struct {
	DownPane
	Request CloseRequestResult
}

// DownExecution keeps the attempts in execution order and the evidence used
// to decide whether to finish the launch or hire.
type DownExecution struct {
	Panes   []DownPaneResult
	Outcome LaunchDown
}

// RecordClose adds the result of one close or preview.
func (d *DownExecution) RecordClose(pane DownPane, dry bool, err error) {
	request := CloseRequestAccepted
	switch {
	case dry:
		request = ClosePreviewed
	case err != nil:
		request = CloseRequestRefused
	}
	d.Panes = append(d.Panes, DownPaneResult{DownPane: pane, Request: request})
}

// DownCounts distinguishes the panes belonging to members, hires and the watcher.
type DownCounts struct{ Members, Workers, Watchers int }

// Total is the number of accepted or previewed close requests.
func (c DownCounts) Total() int { return c.Members + c.Workers + c.Watchers }

// Counts includes accepted close requests and planned closes in a preview.
func (d DownExecution) Counts() DownCounts {
	var count DownCounts
	for _, pane := range d.Panes {
		if pane.Request != CloseRequestAccepted && pane.Request != ClosePreviewed {
			continue
		}
		switch {
		case pane.Watcher:
			count.Watchers++
		case pane.Worker:
			count.Workers++
		default:
			count.Members++
		}
	}
	return count
}

// DownNoticeKind distinguishes reports made before closing from their summaries.
type DownNoticeKind uint8

// Notices cover individual close plans and their final counts.
const (
	DownMissingMember DownNoticeKind = iota + 1
	DownClosingMember
	DownClosingCaller
	DownClosingWorkerCaller
	DownClosingStopped
	DownClosingWorker
	DownClosingWorkerTab
	DownNothingVisible
	DownSkippedWorker
	DownCompleted
)

// DownNotice is reportable progress from a down or its preview.
type DownNotice struct {
	Kind           DownNoticeKind
	Dry            bool
	Target         name.Seen
	Pane           DownPane
	Count, Missing int
}

func (DownNotice) staffingReport() {}

// Notice identifies the close to report before issuing the request.
func (p DownPane) Notice(dry bool) DownNotice {
	kind := DownClosingMember
	switch {
	case p.Caller && p.Worker:
		kind = DownClosingWorkerCaller
	case p.Caller:
		kind = DownClosingCaller
	case p.Stopped:
		kind = DownClosingStopped
	case p.Worker:
		kind = DownClosingWorker
	}
	return DownNotice{Kind: kind, Pane: p, Dry: dry}
}

// InstanceSummary chooses between a close count and an already absent launch.
func (d DownExecution) InstanceSummary(teamInstance name.Seen, dry bool, missing int) DownNotice {
	count := d.Counts().Total()
	if count == 0 {
		return DownNotice{Kind: DownNothingVisible, Target: teamInstance, Dry: dry}
	}
	return DownNotice{Kind: DownCompleted, Dry: dry, Count: count, Missing: missing}
}

// WorkerSummary reports a worker skipped only when neither pane nor tab closed.
func (d DownExecution) WorkerSummary(worker name.Seen, dry, tabClosed bool) DownNotice {
	count := d.Counts().Total()
	if count == 0 && !tabClosed {
		return DownNotice{Kind: DownSkippedWorker, Target: worker, Dry: dry}
	}
	return DownNotice{Kind: DownCompleted, Dry: dry, Count: count}
}

// DownTimeout describes remaining panes in the order they are reported.
type DownTimeout struct {
	Target         name.Seen
	Remaining      []name.Seen
	Milliseconds   int
	Worker, Caller bool
}

func (e *DownTimeout) Error() string { return "timed out waiting for panes to close" }

// InstanceTimeout keeps the planned close order, then appends panes that were not
// in that phase's plan in the order they were observed.
func (p InstanceDownPlan) InstanceTimeout(teamInstance name.Seen, caller PaneRef, milliseconds int, remaining []DownPlacement) *DownTimeout {
	labels := make(map[PaneRef]name.Seen, len(remaining))
	for _, pane := range remaining {
		labels[pane.Pane] = pane.Name
	}
	result := &DownTimeout{Target: teamInstance, Caller: caller != "", Milliseconds: milliseconds}
	for _, pane := range p.Panes {
		if label, exists := labels[pane.Pane]; exists {
			result.Remaining = append(result.Remaining, label)
			delete(labels, pane.Pane)
		}
	}
	for _, pane := range remaining {
		if label, exists := labels[pane.Pane]; exists {
			result.Remaining = append(result.Remaining, label)
		}
	}
	return result
}

// WorkerTimeout retains the pane order from the final worker observation.
func WorkerTimeout(worker name.Seen, milliseconds int, remaining []DownPlacement) *DownTimeout {
	result := &DownTimeout{Target: worker, Worker: true, Milliseconds: milliseconds}
	for _, pane := range remaining {
		result.Remaining = append(result.Remaining, pane.Name)
	}
	return result
}
