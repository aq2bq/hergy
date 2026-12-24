package display

import (
	"slices"
	"testing"

	"github.com/aq2bq/hergy/internal/agentcli"
	"github.com/aq2bq/hergy/internal/domain/agentkind"
	domainname "github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/staffing"
)

func TestSignalNotesKeepLaunchWarnings(t *testing.T) {
	if err := i18n.Init(); err != nil {
		t.Fatal(err)
	}
	short, err := domainname.ParseMemberName("lead")
	if err != nil {
		t.Fatal(err)
	}
	var starts []staffing.MemberStart
	for _, tc := range []struct{ kind, skipped string }{
		{"claude", agentcli.SkippedArgs}, {"opencode", agentcli.SkippedEnv}, {"opencode", agentcli.SkippedStandalone}, {"future-agent", agentcli.SkippedKind},
	} {
		starts = append(starts, staffing.MemberStart{Short: short.Short(), Kind: agentkind.FromProfile(tc.kind), Signal: staffing.Signal{Skipped: tc.skipped}})
	}
	want := []string{
		"lead (claude): the profile passes the same start argument itself, so no turn-end signal is wired\n",
		"lead (opencode): the profile's OPENCODE_CONFIG_CONTENT is not JSON hergy can add to, so no turn-end signal is wired\n",
		"lead (opencode): not --standalone, so no turn-end signal is wired (a shared server does not read the pane's environment)\n",
	}
	if got := SignalNotes(starts); !slices.Equal(got, want) {
		t.Fatalf("signal notes = %q, want %q", got, want)
	}
}
