package display

import (
	"strings"

	"github.com/aq2bq/hergy/internal/display/hqprogress"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/staffing/progress"
)

// Progress describes a launcher step without exposing the launcher to a UI.
type Progress struct {
	Stage, Member    string
	State            progress.MemberState
	Pane             string
	TabID, Workspace string
	Waiting          *Waiting
	CreatedTab       string
	CreatedPanes     int
}

// Waiting is the startup question that the person answers in Rex.
type Waiting struct{ Member, Agent, Workspace, Tab, Pane string }

// LaunchDoneText renders the final progress line.
func LaunchDoneText(launch hqprogress.Launch) string {
	subject := launch.Instance
	if launch.Action == ActionRefresh || launch.Action == ActionApply {
		subject = strings.Join(launch.Members, i18n.T("list.separator"))
	}
	return i18n.Tf("web.hq.started", subject)
}

// wayOn tells the user how to continue after answering a startup question.
func wayOn(launch hqprogress.Launch, member string) string {
	switch launch.Action {
	case ActionRefresh:
		return i18n.Tf("web.hq.raise_command", member)
	case ActionApply:
		return i18n.Tf("web.apply.command", member)
	}
	return StartCommand(launch.Template, launch.Instance)
}

// ObserveLaunch projects one startup event to the headquarters progress view.
func ObserveLaunch(op *hqprogress.Operation, event Progress) {
	op.Update(func(launch *hqprogress.Launch, step func(string, string)) {
		if event.TabID != "" && launch.Tab.ID != event.TabID {
			launch.Tab.ID = event.TabID
		}
		if event.Waiting != nil {
			launch.Phase = "awaiting"
			launch.Waiting = &hqprogress.Waiting{
				Member: event.Waiting.Member, Agent: event.Waiting.Agent,
				Workspace: event.Waiting.Workspace, Tab: event.Waiting.Tab,
				Pane: event.Waiting.Pane, Command: wayOn(*launch, event.Waiting.Member),
			}
		} else if launch.Phase == "awaiting" {
			launch.Phase = "starting"
			launch.Waiting = nil
		}
		if event.CreatedTab != "" {
			step("done", i18n.Tf("web.hq.tab_created", event.CreatedTab))
		}
		if event.CreatedPanes > 0 {
			step("done", i18n.Tf("web.hq.panes_created", event.CreatedPanes))
		}
		if event.Stage != "" {
			step("stage", event.Stage)
		}
		if event.State == progress.StartupPromptReceived && event.Member != "" {
			step("member", i18n.Tf("web.hq.member_started", event.Member))
		}
	})
}

// StartCommand renders the command to start the named launch.
func StartCommand(template, name string) string {
	command := "hergy up " + template
	if name != template {
		command += " --as " + name
	}
	return command
}

// ApplyProgress is one member's line of the apply's progress.
func ApplyProgress(action staffing.Action, member string) string {
	key := "apply.progress_resend"
	switch action {
	case staffing.Reprompt, staffing.Cannot:
	case staffing.Start:
		key = "apply.progress_start"
	case staffing.Refresh:
		key = "apply.progress_restart"
	case staffing.RewriteInstructions:
		key = "apply.progress_rewrite_instructions"
	case staffing.ResumeWithInstructions:
		key = "apply.progress_resume_instructions"
	}
	return i18n.Tf(key, member)
}
