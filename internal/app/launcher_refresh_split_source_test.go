package app_test

import (
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/i18n"
)

func TestRexApplyRestartsMembersAndUsesTheReplacementAsSplitSource(t *testing.T) {
	f := newRexLaunch(t, "lead")
	f.boot(t)
	lead := f.paneOf("demo-lead")
	f.starts = append(f.starts, f.member("newcomer"))
	f.useLauncher(3000)
	if err := f.ApplyPlacements(f.starts, "", nil); err != nil {
		t.Fatalf("refresh existing and missing members: %v", err)
	}
	replacement := f.paneOf("demo-lead")
	if replacement == "" || replacement == lead || !f.Received("demo-newcomer") {
		t.Fatalf("lead = %s (old %s), trace = %s", replacement, lead, f.trace(t))
	}
	if want := "run demo-newcomer " + f.tabID() + " " + replacement.String(); !strings.Contains(f.trace(t), want) {
		t.Errorf("refresh trace omitted %q: %s", want, f.trace(t))
	}
	for _, want := range []string{
		i18n.Tf("launcher.refresh_restarted", "demo-lead"),
		"started: demo-newcomer (tab demo (" + f.tabID() + "))\n",
		i18n.Tf("launcher.refresh_added_next", f.team.Observation()),
	} {
		if !strings.Contains(f.out.String(), want) {
			t.Errorf("refresh output omitted %q: %s", want, &f.out)
		}
	}
}
