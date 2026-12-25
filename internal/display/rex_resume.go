package display

import (
	"strings"

	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/rexclient/rexrules"
)

// RexResumeWarning explains why Rex may not restore one member or the watcher.
// The only details from argv are flag names.
type RexResumeWarning struct {
	Member string          `json:"member"`
	Reason rexrules.Reason `json:"reason"`
	Flags  []string        `json:"flags,omitempty"`
}

// Text renders a warning with the member, reason and applicable details.
func (w RexResumeWarning) Text() string {
	reason := string(w.Reason)
	switch w.Reason {
	case rexrules.NoRule, rexrules.FlagNotListed, rexrules.FlagValue, rexrules.ExtraArgument, rexrules.WrongDir,
		"config_incomplete", "rules_missing", "rules_broken", "rules_outdated", "rules_unloaded":
		reason = i18n.T("rex.resume.reason." + reason)
	}
	switch w.Reason {
	case "rules_missing", "rules_broken", "rules_outdated", "rules_unloaded":
		reason = i18n.Tf("rex.resume.install_hint", reason)
	default:
		if len(w.Flags) > 0 {
			reason = i18n.Tf("rex.resume.reason_flags", reason, strings.Join(w.Flags, ", "))
		}
	}
	return i18n.Tf("rex.resume.warning", w.Member, reason)
}

// ReturnWindowHint renders the command that returns a moved Rex window.
func ReturnWindowHint(label, window, session, destination string) string {
	if window == "" {
		window = "WINDOW"
	}
	return i18n.Tf("rex.return_window", label, window, session, destination)
}
