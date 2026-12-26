package display

import (
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/staffing"
)

func TestStartupNextNamesTheWayOnForEachCommand(t *testing.T) {
	if err := i18n.Init(); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		label string
		next  staffing.StartupContinuation
		words string
	}{
		{"up", staffing.StartupContinuation{Operation: staffing.StartupUp, Instance: "demo", Up: "hergy up demo"}, "hergy up demo"},
		{"hire", staffing.StartupContinuation{Operation: staffing.StartupHire}, "hergy hire"},
		{"refresh", staffing.StartupContinuation{Operation: staffing.StartupRefresh}, "hergy refresh demo-lead"},
	} {
		t.Run(tc.label, func(t *testing.T) {
			if command := startupCommand(tc.next, "demo-lead"); !strings.Contains(command, tc.words) {
				t.Errorf("command = %q, want %q", command, tc.words)
			}
			line := StartupWaitLine(&staffing.StartupWait{StartupContinuation: tc.next, Member: "demo-lead", TabID: "fixture-tab"})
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
