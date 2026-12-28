package turntaking

import (
	"time"

	"github.com/aq2bq/hergy/internal/recovery"
	"github.com/aq2bq/hergy/internal/staffing"
)

// StatusObservation combines a Staffing roster entry with terminal and recovery facts.
type StatusObservation struct {
	Member           staffing.StatusMember
	Report           string
	Readiness        Readiness
	UnchangedMinutes *int
	Recovery         *StatusRecovery
	Session          *StatusSession
}

// StatusRecovery identifies the recovery phase that applies to this status row.
type StatusRecovery struct {
	Phase        recovery.Phase
	Disposition  recovery.RecipientDisposition
	Conversation staffing.ConversationRef
}

// StatusSession identifies the session of a pane that moved.
type StatusSession struct {
	ID, Label        string
	Window, ReturnTo string
}

// StatusRoster is the complete team instance input to a status reading, in Staffing order.
type StatusRoster struct {
	Members  []StatusObservation
	Turn     *DisplayReading
	Watching bool
}

// StatusScreen is a roster entry whose terminal should be observed.
type StatusScreen struct {
	Index int
	Name  string
}

// Screens selects live members' screens before reading terminal contents.
func (r StatusRoster) Screens() []StatusScreen {
	var screens []StatusScreen
	for i, observation := range r.Members {
		if member := observation.Member; member.Live && !member.Worker {
			screens = append(screens, StatusScreen{Index: i, Name: member.Name})
		}
	}
	return screens
}

// StatusReading supplies the ordered member lines and summary of one team instance.
type StatusReading struct {
	Rows             []StatusLine
	Members, Workers int
	Activity         ActivityJudgement
	MovedSession     *StatusSession
}

// StatusMark says how the current report should appear in the row.
type StatusMark uint8

// Status marks distinguish literal reports, absence, and annotated activity.
const (
	StatusReported   StatusMark = iota // Show the reported status as it is.
	StatusAbsent                       // There is no live member or worker to report.
	StatusUnchanged                    // The working status has an elapsed time without a change.
	StatusPermission                   // The member or worker is waiting for permission.
)

// StatusLine is one member or worker's status and its annotations.
type StatusLine struct {
	Name, Report     string
	Mark             StatusMark
	Live, Worker     bool
	UnchangedMinutes *int
	Recovery         *StatusRecovery
	Session          *StatusSession
}

// Read keeps Staffing's roster order and decides the marks and team instance activity.
func (r StatusRoster) Read(now time.Time) StatusReading {
	reading := StatusReading{Rows: make([]StatusLine, 0, len(r.Members))}
	activity := make([]ActivityObservation, 0, len(r.Members))
	for _, observation := range r.Members {
		line := observation.line()
		reading.Rows = append(reading.Rows, line)
		if line.Worker {
			reading.Workers++
		} else {
			reading.Members++
		}
		if reading.MovedSession == nil && line.Session != nil {
			reading.MovedSession = line.Session
		}
		if line.Live {
			state := observation.Readiness.ActivityState()
			activity = append(activity, ActivityObservation{Label: line.Name, Working: state == ActivityWorking,
				Blocked: state == ActivityBlocked, Stopped: state == ActivityStopped})
		}
	}
	reading.Activity = JudgeActivity(r.Turn, r.Watching, activity, now)
	return reading
}

func (o StatusObservation) line() StatusLine {
	line := StatusLine{Name: o.Member.Name, Report: o.Report, Live: o.Member.Live, Worker: o.Member.Worker,
		UnchangedMinutes: o.UnchangedMinutes, Recovery: o.Recovery, Session: o.Session}
	switch {
	case !line.Live:
		line.Mark = StatusAbsent
	case o.Readiness == Working && line.UnchangedMinutes != nil:
		line.Mark = StatusUnchanged
	case o.Readiness == WaitingForPermission:
		line.Mark = StatusPermission
	}
	return line
}
