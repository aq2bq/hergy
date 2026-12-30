package display

import "github.com/aq2bq/hergy/internal/staffing"

// ApplyHow projects a Staffing decision to the shared CLI and HTTP JSON value.
func ApplyHow(action staffing.Action) string {
	switch action {
	case staffing.Start:
		return "start"
	case staffing.Refresh:
		return "restart"
	case staffing.Reprompt:
		return "resend"
	case staffing.RewriteInstructions:
		return "rewrite_instructions"
	case staffing.ResumeWithInstructions:
		return "resume_with_instructions"
	default:
		return "cannot"
	}
}
