package display

import (
	"strings"

	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/staffing"
)

// startFailureText is what a start that stopped partway says, the same on the
// command line and on a screen (d-5f02): the member Rex refused, Rex's own
// reason in words, who started and what remains, and the command that goes on,
// with the project it is typed in. project is the project's name, and command the
// way on, as the command line writes it.
func startFailureText(f staffing.StartFailure, project, command string) string {
	lines := []string{StartFailureCause(f)}
	if len(f.Started) > 0 {
		lines = append(lines, i18n.Tf("launch.failed_started", strings.Join(f.Started, i18n.T("list.separator"))))
	} else {
		lines = append(lines, i18n.T("launch.failed_none_started"))
	}
	// A start that made no pane left no team instance to put away: it does not count as
	// running, and the way on is the start again rather than a stop first.
	if f.Panes > 0 {
		lines = append(lines, i18n.Tf("launch.failed_left", f.Tab, f.Panes), i18n.T("launch.failed_running"))
	} else {
		lines = append(lines, i18n.T("launch.failed_left_none"))
	}
	lines = append(lines, i18n.Tf("launch.failed_next", project, command))
	return strings.Join(lines, i18n.T("launch.failed_gap"))
}

// StartFailureCause renders the reason a launch stopped.
func StartFailureCause(f staffing.StartFailure) string {
	reason := strings.TrimRight(f.Reason, "。. ")
	if f.Member != "" {
		return i18n.Tf("launch.failed_member", f.Member, reason)
	}
	return i18n.Tf("launch.failed_no_member", reason)
}

// FailedStartCommand is the command that goes on after a start stopped partway:
// a start that left panes behind is put away first, and one that left nothing is
// started again.
func FailedStartCommand(f staffing.StartFailure, team, up string) string {
	if f.Panes == 0 {
		return up
	}
	return i18n.Tf("launch.fix_boot", team, up)
}

// LaunchFailure retains typed recovery facts for both CLI and screen adapters.
type LaunchFailure struct {
	Failed           staffing.StartFailure
	Project, Command string
}

func (e *LaunchFailure) Error() string { return startFailureText(e.Failed, e.Project, e.Command) }
