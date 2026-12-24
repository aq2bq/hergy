package ops

import (
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/ops/internal/harness"
	"github.com/aq2bq/hergy/internal/ops/internal/screenlog"
	"github.com/aq2bq/hergy/internal/staffing"
)

// wireStart gives one start its harness's turn-end signal (r-378e): the one
// place a start is wired, so every way a member is built (up, hire, refresh,
// apply, the screens) starts it the same.
func wireStart(start *staffing.MemberStart, teamName string) {
	dir, err := screenlog.DefaultDir()
	if err != nil {
		dir = ""
	}
	harness.Wire(start, teamName, harness.Here{Bin: executable(), StateDir: dir})
}

// pluginNote refreshes the files drivers share across launches.
func pluginNote() string {
	dir, err := screenlog.DefaultDir()
	if err == nil {
		err = harness.PrepareLaunchFiles(harness.Here{StateDir: dir, Bin: executable()})
	}
	if err != nil {
		return i18n.Tf("launcher.plugin_failed", err.Error(), "")
	}
	return ""
}

// signalNotes says which members got no signal although their harness
// has one, and why: the profile passes the same argument or environment, or
// opencode runs without --standalone (d-e511).
func signalNotes(starts []staffing.MemberStart) []string {
	var notes []string
	for _, s := range starts {
		switch s.Signal.Skipped {
		case harness.SkippedArgs:
			notes = append(notes, i18n.Tf("launcher.signal_skipped_args", s.Short.String(), s.Kind.String(), ""))
		case harness.SkippedEnv:
			notes = append(notes, i18n.Tf("launcher.signal_skipped_env", s.Short.String(), ""))
		case harness.SkippedStandalone:
			notes = append(notes, i18n.Tf("launcher.signal_skipped_standalone", s.Short.String(), ""))
		}
	}
	return notes
}
