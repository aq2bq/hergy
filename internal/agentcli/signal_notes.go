package agentcli

import (
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/staffing"
)

// SignalNotes says which members got no signal although their harness
// has one, and why: the profile passes the same argument or environment, or
// opencode runs without --standalone (d-e511).
func SignalNotes(starts []staffing.MemberStart) []string {
	var notes []string
	for _, s := range starts {
		switch s.Signal.Skipped {
		case SkippedArgs:
			notes = append(notes, i18n.Tf("launcher.signal_skipped_args", s.Short.String(), s.Kind.String(), ""))
		case SkippedEnv:
			notes = append(notes, i18n.Tf("launcher.signal_skipped_env", s.Short.String(), ""))
		case SkippedStandalone:
			notes = append(notes, i18n.Tf("launcher.signal_skipped_standalone", s.Short.String(), ""))
		}
	}
	return notes
}
