package display

import (
	"errors"
	"strings"

	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/staffing/progress"
	"github.com/aq2bq/hergy/internal/words"
)

// StaffingStage renders the current operation stage.
func StaffingStage(step progress.Step) string {
	switch step.Stage {
	case progress.Preflight:
		return i18n.T("progress.stage.preflight")
	case progress.CreatingPanes:
		return i18n.T("progress.stage.creating_panes")
	case progress.CreatingTab:
		return i18n.T("progress.stage.creating_tab")
	case progress.ClosingMembers:
		return i18n.T("progress.stage.closing")
	case progress.CheckingMember:
		return i18n.Tf("progress.stage.checking", step.Member)
	case progress.RecheckingMember:
		return i18n.Tf("progress.stage.rechecking", step.Member)
	case progress.StartingMember:
		return i18n.Tf("progress.stage.starting", step.Member)
	case progress.SubmittingPrompt:
		return i18n.Tf("progress.stage.submitting", step.Member)
	case progress.AwaitingAnswer:
		return i18n.Tf("progress.stage.awaiting", step.Member)
	default:
		return ""
	}
}

// StaffingReport renders one notice.
func StaffingReport(report staffing.OperationReport) string {
	switch r := report.(type) {
	case staffing.DownNotice:
		return downNotice(r.Detail())
	case staffing.StartupWait:
		return i18n.Tf("launcher.startup_blocked", r.Member, tabNamed(r.Tab, r.TabID), r.Pane, r.Kind)
	case staffing.BootCompleted:
		return i18n.Tf("launcher.boot_complete", r.Instance, r.TabID)
	case staffing.BootPromptsSubmitted:
		return i18n.T("launcher.boot_submitted")
	case staffing.WatcherFailed:
		return i18n.Tf("launcher.watcher_failed", r.Instance, r.Cause.Error(), r.Instance)
	case staffing.WatcherStarted:
		return i18n.Tf("launcher.watcher_started", r.Instance, r.Pane)
	case staffing.WatcherSized:
		return i18n.Tf("launcher.watcher_rows", r.Pane, r.Rows)
	case staffing.MemberFocused:
		return i18n.Tf("focus.focused", r.Member)
	case staffing.WorkerHired:
		return i18n.Tf("launcher.hired", r.Member, r.TabID)
	case staffing.MemberPromptSubmitted:
		return i18n.Tf("launcher.submitted", r.Member, r.Pane)
	case staffing.StartupResumed:
		return i18n.Tf("launcher.startup_unblocked", r.Member)
	case staffing.MembersRestarted:
		return i18n.Tf("launcher.refresh_restarted", strings.Join(r.Members, ", "))
	case staffing.MembersAdded:
		return i18n.Tf("launcher.refresh_added", strings.Join(r.Members, ", "), tabNamed(r.Tab, r.TabID))
	case staffing.ResendSuggested:
		return i18n.Tf("next", i18n.Tf("launcher.refresh_added_next", r.Instance)) + "\n"
	case staffing.PromptsResent:
		return i18n.Tf("launcher.reprompt_submitted", strings.Join(r.Members, ", "))
	}
	return ""
}

func tabNamed(label, id string) string {
	if label == "" || id == "" {
		return id
	}
	return i18n.Tf("launcher.tab_named", label, id)
}

// StartupWaitLine tells the user how to continue after interrupting a question.
func StartupWaitLine(wait *staffing.StartupWait) string {
	if wait == nil {
		return ""
	}
	tab := tabNamed(wait.Tab, wait.TabID)
	switch next := wait.Continuation.(type) {
	case staffing.StartupUp:
		return i18n.Tf("launcher.startup_next_up", tab, wait.Member, next.Instance, next.Command)
	case staffing.StartupHire:
		return i18n.Tf("launcher.startup_next_hire", tab, wait.Member)
	case staffing.StartupRefresh:
		return i18n.Tf("launcher.startup_next_refresh", tab, wait.Member)
	}
	panic("missing startup continuation")
}

func startupCommand(next staffing.StartupContinuation, member string) string {
	switch next := next.(type) {
	case staffing.StartupUp:
		return i18n.Tf("launcher.startup_command_up", next.Instance, next.Command)
	case staffing.StartupHire:
		return i18n.T("launcher.startup_command_hire")
	case staffing.StartupRefresh:
		return i18n.Tf("launcher.startup_command_refresh", member)
	}
	panic("missing startup continuation")
}

func downNotice(notice staffing.DownNoticeDetail) string {
	switch r := notice.(type) {
	case staffing.DownMissingMember:
		if r.Dry {
			return i18n.Tf("down.would_skip", r.Target)
		}
		return i18n.Tf("down.skipped", r.Target)
	case staffing.DownClosingMember:
		return closePaneText(r.PaneCloseNotice, "down.would_close", "down.closing")
	case staffing.DownClosingCaller:
		return closePaneText(r.PaneCloseNotice, "down.would_close_self", "down.closing_self")
	case staffing.DownClosingWorkerCaller:
		return closePaneText(r.PaneCloseNotice, "down.would_close_worker_self", "down.closing_worker_self")
	case staffing.DownClosingStopped:
		return closePaneText(r.PaneCloseNotice, "down.would_close_stopped", "down.closing_stopped")
	case staffing.DownClosingWorker:
		return closePaneText(r.PaneCloseNotice, "down.would_close_worker", "down.closing_worker")
	case staffing.DownClosingWorkerTab:
		if r.Dry {
			return i18n.Tf("down.would_close_tab", r.Target)
		}
		return i18n.Tf("down.closing_tab", r.Target)
	case staffing.DownNothingVisible:
		return i18n.Tf("down.absent_only", r.Target)
	case staffing.DownSkippedWorker:
		return i18n.Tf("down.skipped", r.Target)
	case staffing.DownCompleted:
		if r.Dry {
			return i18n.Tf("down.dry_done", r.Count, r.Missing)
		}
		return i18n.Tf("down.done", r.Count, r.Missing)
	}
	panic("missing down notice detail")
}

func closePaneText(r staffing.PaneCloseNotice, preview, closing string) string {
	if r.Dry {
		return i18n.Tf(preview, r.Name, r.Pane)
	}
	return i18n.Tf(closing, r.Name, r.Pane)
}

type staffingReportError struct {
	message string
	cause   error
}

func (e staffingReportError) Error() string { return e.message }
func (e staffingReportError) Unwrap() error { return e.cause }

// StaffingError renders a Staffing failure at the caller's presentation boundary.
func StaffingError(err error) error {
	if missing, ok := errors.AsType[*staffing.MissingPlacementPanes](err); ok {
		return words.Errorf("refresh.no-pane", i18n.English, strings.Join(missing.Members, i18n.T("list.separator")))
	}
	if timeout, ok := errors.AsType[*staffing.DownTimeout](err); ok {
		key := "error.team_not_gone"
		switch {
		case timeout.Worker:
			key = "error.worker_not_gone"
		case timeout.Caller:
			key = "error.team_not_gone_self"
		}
		names := make([]string, len(timeout.Remaining))
		for i, name := range timeout.Remaining {
			names[i] = name.String()
		}
		return staffingReportError{i18n.Tf(key, strings.Join(names, ", "), timeout.Milliseconds, timeout.Target), err}
	}
	if ended, ok := errors.AsType[*staffing.StartupEnded](err); ok {
		return staffingReportError{i18n.Tf("error.startup_ended", ended.Member, ended.Kind, startupCommand(ended.Continuation, ended.Member)), err}
	}
	return err
}
