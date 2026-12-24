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
	names := []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j"}
	states := []progress.MemberState{
		progress.NotStarted, progress.PaneCreated, progress.StartRequested,
		progress.Ready, progress.PromptRequested, progress.StartupPromptReceived,
		progress.PromptUndelivered, progress.PromptResent, progress.Blocked, progress.Unmarked,
	}
	for state := range progress.MemberStateCount {
		if !slices.Contains(states, state) {
			t.Errorf("no failure report expectation for member state %d", state)
		}
	}
	report := progress.Start(names)
	report.TabID = "tab-1"
	report.Place("b", "pane-2")
	for i, state := range states[1:] {
		report.Mark(names[i+1], state)
	}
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
		"  member: j (pane -, [[]])",
		"note: existing panes/processes are kept. A failed request may already have taken effect.",
		"note: inspect live state before retrying; bootstrap prompts are never retried automatically.",
	}
	if got := MemberProgressReport(report.Reading()); !slices.Equal(got, want) {
		t.Fatalf("progress report = %q, want %q", got, want)
	}
}
