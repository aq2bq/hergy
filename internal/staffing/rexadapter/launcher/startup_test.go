package launcher

import (
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/staffing"
)

func TestStartupNextNamesTheWayOnForEachCommand(t *testing.T) {
	if err := i18n.Init(); err != nil {
		t.Fatal(err)
	}
	team, _ := name.ParseTeamName("demo")
	memberName, _ := name.ParseMemberName("lead")
	agent, _ := team.Member(memberName)
	member := &staffing.MemberStart{Name: agent, Short: memberName.Short()}
	for _, tc := range []struct {
		label string
		next  StartupNext
		words string
	}{
		{"up", NextUp("demo", "hergy up demo"), "hergy up demo"},
		{"hire", NextHire(), "hergy hire"},
		{"refresh", NextRefresh(), "hergy refresh demo-lead"},
	} {
		t.Run(tc.label, func(t *testing.T) {
			if command := tc.next.Command(member); !strings.Contains(command, tc.words) {
				t.Errorf("command = %q, want %q", command, tc.words)
			}
			line := tc.next.Line(member, "fixture-tab")
			for _, want := range []string{"fixture-tab", "demo-lead", tc.words} {
				if !strings.Contains(line, want) {
					t.Errorf("interrupt line = %q, want %q", line, want)
				}
			}
		})
	}
}

func TestStartupTabNamedWithOnlyOneIdentifier(t *testing.T) {
	if err := i18n.Init(); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		label, id, want string
	}{
		{"", "window-id", "window-id"},
		{"unavailable", "", ""},
		{"demo", "window-id", i18n.Tf("launcher.tab_named", "demo", "window-id")},
	} {
		if got := tabNamed(tc.label, tc.id); got != tc.want {
			t.Errorf("tabNamed(%q, %q) = %q, want %q", tc.label, tc.id, got, tc.want)
		}
	}
}
