package display

import (
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/staffing/progress"
)

// MemberProgressReport renders the failure report for a Staffing operation.
func MemberProgressReport(reading progress.Reading) []string {
	lines := []string{i18n.Tf("progress.stopped", StaffingStage(reading.Stage))}
	if reading.TabID != "" {
		lines = append(lines, i18n.Tf("progress.created_tab", reading.TabID))
	}
	for _, member := range reading.Members {
		pane := string(member.Pane)
		if pane == "" {
			pane = "-"
		}
		lines = append(lines, i18n.Tf("progress.member", member.Name, pane, memberProgressText(member.State)))
	}
	return append(lines, i18n.T("progress.kept"), i18n.T("progress.inspect"))
}

func memberProgressText(state progress.MemberState) string {
	switch state {
	case progress.NotStarted:
		return i18n.T("progress.mark.not_started")
	case progress.PaneCreated:
		return i18n.T("progress.mark.pane_created")
	case progress.StartRequested:
		return i18n.T("progress.mark.start_requested")
	case progress.Ready:
		return i18n.T("progress.mark.ready")
	case progress.PromptRequested:
		return i18n.T("progress.mark.prompt_requested")
	case progress.StartupPromptReceived, progress.PromptResent:
		return i18n.T("progress.mark.bootstrap_submitted")
	case progress.PromptUndelivered:
		return i18n.T("progress.mark.bootstrap_undelivered")
	case progress.Blocked:
		return i18n.T("progress.mark.blocked")
	default:
		return "[[]]"
	}
}
