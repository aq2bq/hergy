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

// DownNotice is reportable progress from a down or its preview.
type DownNotice struct {
	detail DownNoticeDetail
}

func (DownNotice) staffingReport() {}

// Detail gives the facts for rendering this notice.
func (n DownNotice) Detail() DownNoticeDetail { return n.detail }

// DownNoticeDetail describes a close, an absent target, or the final counts.
//
//sumtype:decl
type DownNoticeDetail interface{ downNoticeDetail() }

// PaneCloseNotice identifies the pane being closed or previewed.
type PaneCloseNotice struct {
	Name name.Seen
	Pane PaneRef
	Dry  bool
}

type (
	// DownClosingMember reports a close of a member's pane.
	DownClosingMember struct{ PaneCloseNotice }
	// DownClosingCaller reports a close of the calling member's pane.
	DownClosingCaller struct{ PaneCloseNotice }
	// DownClosingWorkerCaller reports a close of the calling worker's pane.
	DownClosingWorkerCaller struct{ PaneCloseNotice }
	// DownClosingStopped reports a close of a stopped pane.
	DownClosingStopped struct{ PaneCloseNotice }
	// DownClosingWorker reports a close of a worker's pane.
	DownClosingWorker struct{ PaneCloseNotice }

	// DownMissingMember reports a requested member that is absent.
	DownMissingMember struct {
		Target name.Seen
		Dry    bool
	}
	// DownClosingWorkerTab reports a close of a worker's tab.
	DownClosingWorkerTab struct {
		Target name.Seen
		Dry    bool
	}
	// DownNothingVisible reports an instance with no visible panes to close.
	DownNothingVisible struct{ Target name.Seen }
	// DownSkippedWorker reports a worker with neither a pane nor a tab to close.
	DownSkippedWorker struct{ Target name.Seen }

	// DownCompleted reports the accepted or previewed pane closes and absent members.
	DownCompleted struct {
		Count, Missing int
		Dry            bool
	}
)

func (DownClosingMember) downNoticeDetail()       {}
func (DownClosingCaller) downNoticeDetail()       {}
func (DownClosingWorkerCaller) downNoticeDetail() {}
func (DownClosingStopped) downNoticeDetail()      {}
func (DownClosingWorker) downNoticeDetail()       {}
func (DownMissingMember) downNoticeDetail()       {}
func (DownClosingWorkerTab) downNoticeDetail()    {}
func (DownNothingVisible) downNoticeDetail()      {}
func (DownSkippedWorker) downNoticeDetail()       {}
func (DownCompleted) downNoticeDetail()           {}

// MissingMemberNotice identifies the absent member in a down plan.
func MissingMemberNotice(target name.Seen, dry bool) DownNotice {
	return DownNotice{DownMissingMember{Target: target, Dry: dry}}
}

// ClosingWorkerTabNotice identifies the worker whose tab will close.
func ClosingWorkerTabNotice(target name.Seen, dry bool) DownNotice {
	return DownNotice{DownClosingWorkerTab{Target: target, Dry: dry}}
}

// Notice identifies the close to report before issuing the request.
func (p DownPane) Notice(dry bool) DownNotice {
	pane := PaneCloseNotice{Name: p.Name, Pane: p.Pane, Dry: dry}
	switch {
	case p.Caller && p.Worker:
		return DownNotice{DownClosingWorkerCaller{pane}}
	case p.Caller:
		return DownNotice{DownClosingCaller{pane}}
	case p.Stopped:
		return DownNotice{DownClosingStopped{pane}}
	case p.Worker:
		return DownNotice{DownClosingWorker{pane}}
	}
	return DownNotice{DownClosingMember{pane}}
}

// InstanceSummary chooses between a close count and an already absent launch.
func (d DownExecution) InstanceSummary(teamInstance name.Seen, dry bool, missing int) DownNotice {
	count := d.Counts().Total()
	if count == 0 {
		return DownNotice{DownNothingVisible{Target: teamInstance}}
	}
	return DownNotice{DownCompleted{Count: count, Missing: missing, Dry: dry}}
}

// WorkerSummary reports a worker skipped only when neither pane nor tab closed.
func (d DownExecution) WorkerSummary(worker name.Seen, dry, tabClosed bool) DownNotice {
	count := d.Counts().Total()
	if count == 0 && !tabClosed {
		return DownNotice{DownSkippedWorker{Target: worker}}
	}
	return DownNotice{DownCompleted{Count: count, Dry: dry}}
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
