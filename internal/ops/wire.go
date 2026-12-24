package ops

import (
	harness "github.com/aq2bq/hergy/internal/agentcli"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/screenlog"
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

func signalNotes(starts []staffing.MemberStart) []string { return harness.SignalNotes(starts) }
