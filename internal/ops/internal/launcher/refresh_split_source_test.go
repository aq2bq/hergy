package launcher

import (
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/i18n"
)

func TestRexRefreshRestartsMembersAndUsesTheReplacementAsSplitSource(t *testing.T) {
	f := newRexLaunch(t)
	f.starts = f.starts[:1]
	f.boot(t)
	lead := f.paneOf("demo-lead")
	f.starts = append(f.starts, f.member("newcomer"))
	if err := f.Refresh(f.starts, ""); err != nil {
		t.Fatalf("refresh existing and missing members: %v", err)
	}
	replacement := f.paneOf("demo-lead")
	if replacement == "" || replacement == lead || !f.Received("demo-newcomer") {
		t.Fatalf("lead = %s (old %s), trace = %s", replacement, lead, f.trace(t))
	}
	for _, want := range []string{
		"run demo-newcomer " + f.tabID() + " " + replacement.String(),
		i18n.Tf("launcher.refresh_restarted", "demo-lead"),
		i18n.Tf("launcher.refresh_added_next", f.team.Observation()),
	} {
		if !strings.Contains(f.trace(t)+f.out.String(), want) {
			t.Errorf("refresh omitted %q: %s\n%s", want, f.trace(t), &f.out)
		}
	}
}
