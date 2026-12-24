package rexdriver

import (
	"context"
	"time"

	"github.com/aq2bq/hergy/internal/rexclient"
	"github.com/aq2bq/hergy/internal/rexclient/rexid"
	"github.com/aq2bq/hergy/internal/staffing"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
)

// CleanupNotice reports a successful cleanup or the first failure for that replacement.
type CleanupNotice struct {
	Member string
	Pane   staffing.PaneRef
	Err    error
}

// AdvancePendingCleanups retries safe old panes without touching the new
// invocation or adding another Recovery outcome. The returned time is when
// an otherwise stopped pane with recent input should be read again.
func (r *Rex) AdvancePendingCleanups(ctx context.Context, observed staffingfile.Reading) ([]CleanupNotice, time.Time) {
	launch := observed.Staffing()
	if launch == nil || launch.Ref() != r.generation || launch.Name() != r.team {
		return nil, time.Time{}
	}
	check := *r
	check.ctx = ctx
	var notices []CleanupNotice
	var next time.Time
	failures := make(map[staffing.PendingCleanup]bool, len(r.cleanupFailures))
	for _, cleanup := range launch.PendingCleanups() {
		closed, retryAt, err := check.closePendingPane(cleanup)
		if !retryAt.IsZero() && (next.IsZero() || retryAt.Before(next)) {
			next = retryAt
		}
		reported := r.cleanupFailures[cleanup]
		if !closed && (err != nil || reported) {
			failures[cleanup] = true
		}
		if closed || (err != nil && !reported) {
			notices = append(notices, CleanupNotice{Member: cleanup.Current.Member.Name, Pane: cleanup.Previous.Pane, Err: err})
		}
	}
	r.cleanupFailures = failures
	return notices, next
}

func (r *Rex) closePendingPane(cleanup staffing.PendingCleanup) (bool, time.Time, error) {
	before := r.readCleanupPane(cleanup)
	allowed, retryAt := cleanup.CanClose(before, before, time.Now())
	if !allowed {
		return false, retryAt, nil
	}
	closed, err := r.store.CompletePendingCleanup(r.team, cleanup, func() (bool, error) {
		after := r.readCleanupPane(cleanup)
		now := time.Now()
		if allowed, _ := cleanup.CanClose(before, after, now); !allowed {
			// TTY input can change without a Rex event. Schedule a fresh read
			// if the changed observation now needs to wait for quiet.
			_, retryAt = cleanup.CanClose(after, after, now)
			return false, nil
		}
		err := r.closeAttempt(staffingfile.FromAttempt(cleanup.Previous))
		return err == nil, err
	})
	return closed, retryAt, err
}

func (r *Rex) readCleanupPane(cleanup staffing.PendingCleanup) staffing.CleanupObservation {
	old := cleanup.Previous
	reading := staffing.CleanupObservation{Pane: old.Pane}
	block, err := rexid.ParseBlock(string(old.Pane))
	if err != nil {
		return reading
	}
	view, err := r.readView(r.session)
	current := staffingfile.RexAttempt{Label: cleanup.Current.Member.Name, BlockID: string(cleanup.Current.Pane), WindowID: cleanup.CurrentWindow}
	if err != nil || !view.owns(staffingfile.FromAttempt(old)) || !view.owns(current) {
		return reading
	}
	reading.Owned = true
	proc, err := r.process(block)
	if err != nil {
		return reading
	}
	reading.ForegroundPID, reading.ChildPID, reading.Cwd = proc.Foreground.PID, proc.Child.PID, proc.Foreground.Cwd
	if rexclient.Process(proc).Exited() {
		reading.State, reading.ExitCode = staffing.CleanupPaneExited, proc.LastExit.Code
		return reading
	}
	r.readStoppedCleanupProcess(block, old, proc, &reading)
	return reading
}

func (r *Rex) readStoppedCleanupProcess(block rexid.Block, old staffing.Invocation, proc rexProcess, reading *staffing.CleanupObservation) {
	if proc.Foreground.PID <= 0 || proc.LastExit != nil {
		return
	}
	reports, err := r.statuses(block)
	if err != nil {
		return
	}
	report := matchRexStatus(proc, reports, old.Kind)
	switch report.status {
	case rexclient.StatusIdle:
		reading.State = staffing.CleanupPaneIdle
	case rexclient.StatusDone:
		reading.State = staffing.CleanupPaneDone
	case rexclient.StatusAbsent, rexclient.StatusUnknown, rexclient.StatusWorking, rexclient.StatusBlocked, rexclient.StatusError:
		return
	}
	reading.ReportedAt = report.Updated.UTC()
	reading.Started, reading.LastInput = r.cleanupTimes(proc.Foreground.PID)
}

func (r *Rex) cleanupTimes(pid int) (time.Time, time.Time) {
	started, err := rexclient.LocalProcessStarted(r.ctx, pid)
	if err != nil {
		return time.Time{}, time.Time{}
	}
	input, err := rexclient.LastTerminalInput(r.ctx, pid)
	if err != nil {
		return time.Time{}, time.Time{}
	}
	return started.UTC(), input.UTC()
}
