package ops

import (
	"errors"
	"os"
	"strings"

	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/ops/internal/launcher"
)

// startFailureText is what a start that stopped partway says, the same on the
// command line and on a screen (d-5f02): the member herdr refused, herdr's own
// reason in words, who started and what remains, and the command that goes on,
// with the project it is typed in. project is the project's name, and command the
// way on, as the command line writes it.
func startFailureText(f StartFailure, project, command string) string {
	lines := []string{startFailureCause(f)}
	if len(f.Started) > 0 {
		lines = append(lines, i18n.Tf("launch.failed_started", strings.Join(f.Started, i18n.T("list.separator"))))
	} else {
		lines = append(lines, i18n.T("launch.failed_none_started"))
	}
	// A start that made no pane left no team to put away: it does not count as
	// running, and the way on is the start again rather than a stop first.
	if f.Panes > 0 {
		lines = append(lines, i18n.Tf("launch.failed_left", f.Tab, f.Panes), i18n.T("launch.failed_running"))
	} else {
		lines = append(lines, i18n.T("launch.failed_left_none"))
	}
	lines = append(lines, i18n.Tf("launch.failed_next", project, command))
	return strings.Join(lines, i18n.T("launch.failed_gap"))
}

func startFailureCause(f StartFailure) string {
	reason := strings.TrimRight(f.Reason, "。. ")
	if f.Member != "" {
		return i18n.Tf("launch.failed_member", f.Member, reason)
	}
	return i18n.Tf("launch.failed_no_member", reason)
}

// The owner of a newly created place closes it on failure. Keep the cause and
// the progress shown so far, omitting directions for a retained pane.
func startFailureObserver(observe func(Event), rex, disposableWorkspace bool) func(Event) {
	if !disposableWorkspace && (!rex || os.Getenv(envNewRexSession) != "1") {
		return observe
	}
	return func(event Event) {
		if failure, ok := errors.AsType[*LaunchFailure](event.Failure); ok {
			event.Failure = errors.New(startFailureCause(failure.Failed))
		}
		event.Diagnostics = ""
		emit(observe, event)
	}
}

// failedStartCommand is the command that goes on after a start stopped partway:
// a start that left panes behind is put away first, and one that left nothing is
// started again.
func failedStartCommand(f StartFailure, team, up string) string {
	if f.Panes == 0 {
		return up
	}
	return i18n.Tf("launch.fix_boot", team, up)
}

// LaunchFailure retains typed recovery facts for both CLI and screen adapters.
type LaunchFailure struct {
	Failed           StartFailure
	Project, Command string
}

func (e *LaunchFailure) Error() string { return startFailureText(e.Failed, e.Project, e.Command) }

// StartFailure records the facts retained after a partial start.
type StartFailure launcher.StartFailure
