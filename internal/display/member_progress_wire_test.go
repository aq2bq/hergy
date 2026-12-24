package display

import (
	"slices"
	"testing"

	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/staffing/progress"
)

func TestMemberProgressKeepsItsFailureReportText(t *testing.T) {
	if err := i18n.Init(); err != nil {
		t.Fatal(err)
	}
	report := progress.Start([]string{"a", "b", "c", "d", "e", "f", "g", "h", "i"})
	report.TabID = "tab-1"
	report.Place("b", "pane-2")
	report.Mark("b", progress.PaneCreated)
	report.Mark("c", progress.StartRequested)
	report.Mark("d", progress.Ready)
	report.Mark("e", progress.PromptRequested)
	report.Mark("f", progress.StartupPromptReceived)
	report.Mark("g", progress.PromptUndelivered)
	report.Mark("h", progress.PromptResent)
	report.Mark("i", progress.Blocked)
	want := []string{
		"stopped: preflight",
		"tab: tab-1",
		"  member: a (pane -, not started)",
		"  member: b (pane pane-2, pane created)",
		"  member: c (pane -, start requested; readiness not confirmed)",
		"  member: d (pane -, ready; bootstrap not submitted)",
		"  member: e (pane -, confirming bootstrap receipt)",
		"  member: f (pane -, bootstrap received)",
		"  member: g (pane -, bootstrap not received)",
		"  member: h (pane -, bootstrap received)",
		"  member: i (pane -, waiting for permission (a question while starting))",
		"note: existing panes/processes are kept. A failed request may already have taken effect.",
		"note: inspect live state before retrying; bootstrap prompts are never retried automatically.",
	}
	if got := report.Report(); !slices.Equal(got, want) {
		t.Fatalf("progress report = %q, want %q", got, want)
	}
}
