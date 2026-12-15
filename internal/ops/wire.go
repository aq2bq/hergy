package ops

import (
	"github.com/aq2bq/hergy/internal/definition"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/ops/internal/harness"
	"github.com/aq2bq/hergy/internal/ops/internal/screenlog"
)

// wireStart gives one start its harness's turn-end signal (r-378e): the one
// place a start is wired, so every way a member is built (up, hire, refresh,
// apply, the screens) starts it the same.
func wireStart(start *definition.Start, teamName string) {
	dir, err := screenlog.DefaultDir()
	if err != nil {
		dir = ""
	}
	harness.Wire(start, teamName, harness.Here{Bin: executable(), StateDir: dir, CodexHome: harness.CodexHome()})
}

// pluginNote writes hergy's opencode plugin into the state directory, so a
// wired opencode member finds it. A failure is said once and the member's
// stops are seen through herdr instead.
func pluginNote() string { return pluginNoteFor(false) }

func pluginNoteFor(direct bool) string {
	dir, err := screenlog.DefaultDir()
	if err == nil {
		err = harness.WritePlugin(dir)
	}
	if err != nil {
		suffix := ""
		if !direct {
			suffix = i18n.T("launcher.plugin_failed_herdr")
		}
		return i18n.Tf("launcher.plugin_failed", err.Error(), suffix)
	}
	return ""
}

// signalNotes says which members got no signal although their harness
// has one, and why: the profile passes the same argument or environment, or
// opencode runs without --standalone (d-e511).
func signalNotes(starts []definition.Start, direct bool) []string {
	suffix := ""
	if !direct {
		suffix = i18n.T("launcher.unwired_herdr")
	}
	var notes []string
	for _, s := range starts {
		switch s.Signal.Skipped {
		case harness.SkippedArgs:
			notes = append(notes, i18n.Tf("launcher.signal_skipped_args", s.Short.String(), s.Kind, suffix))
		case harness.SkippedEnv:
			notes = append(notes, i18n.Tf("launcher.signal_skipped_env", s.Short.String(), suffix))
		case harness.SkippedStandalone:
			notes = append(notes, i18n.Tf("launcher.signal_skipped_standalone", s.Short.String(), suffix))
		}
	}
	return notes
}
