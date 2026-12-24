package staffing

import (
	"testing"
	"time"
)

func TestPendingCleanupRequiresTheSameStoppedPaneAtClose(t *testing.T) {
	cleanup := PendingCleanup{Previous: Invocation{Pane: "old-pane"}}
	exited := CleanupObservation{Pane: "old-pane", Owned: true, State: CleanupPaneExited}
	if !cleanup.CanClose(exited, exited) {
		t.Fatalf("an unchanged, exited old pane should close: %+v", exited)
	}

	for _, tc := range []struct {
		name   string
		change func(*CleanupObservation)
	}{
		{"pane", func(p *CleanupObservation) { p.Pane = "other-pane" }},
		{"ownership", func(p *CleanupObservation) { p.Owned = false }},
		{"state", func(p *CleanupObservation) { p.State = CleanupPaneUnconfirmed }},
		{"foreground", func(p *CleanupObservation) { p.ForegroundPID++ }},
		{"child", func(p *CleanupObservation) { p.ChildPID++ }},
		{"directory", func(p *CleanupObservation) { p.Cwd = "/another-project" }},
		{"exit code", func(p *CleanupObservation) { p.ExitCode++ }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fresh := exited
			tc.change(&fresh)
			if cleanup.CanClose(exited, fresh) {
				t.Fatalf("changed observation authorized close: %+v", fresh)
			}
		})
	}

	for _, tc := range []struct {
		name   string
		change func(*CleanupObservation)
	}{
		{"other pane", func(p *CleanupObservation) { p.Pane = "other-pane" }},
		{"unowned", func(p *CleanupObservation) { p.Owned = false }},
		{"unconfirmed", func(p *CleanupObservation) { p.State = CleanupPaneUnconfirmed }},
		{"live foreground after exit", func(p *CleanupObservation) { p.ForegroundPID = 10 }},
		{"live child after exit", func(p *CleanupObservation) { p.ChildPID = 12 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			read := exited
			tc.change(&read)
			if cleanup.CanClose(read, read) {
				t.Fatalf("unsafe observation authorized close: %+v", read)
			}
		})
	}
}

func TestPendingCleanupUsesTheSavedExchangeAndCurrentHire(t *testing.T) {
	const member = "demo-worker"
	old := Invocation{Label: member, ID: "previous", Pane: "old-pane", Window: "tab"}
	current := Invocation{Label: member, ID: "current", Pane: "new-pane", Window: "tab"}
	base := Registration{
		Ref: "launch", Hires: []Hire{{Name: member, Time: time.Unix(10, 0)}},
		Invocations:  map[string]Invocation{member: current},
		Replacements: map[string]Replacement{member: {Previous: old, Request: current.ID, Stage: CleanupPending}},
	}
	launch := Restore(base.clone())
	pending := launch.PendingCleanups()
	if len(pending) != 1 || pending[0].Previous != old || !launch.OwnsPendingCleanup(pending[0]) {
		t.Fatalf("pending old pane = %+v", pending)
	}

	for _, tc := range []struct {
		name   string
		change func(*Registration)
	}{
		{"different launch", func(r *Registration) { r.Ref = "another" }},
		{"different hire", func(r *Registration) { r.Hires[0].Time = r.Hires[0].Time.Add(time.Second) }},
		{"lost replacement", func(r *Registration) { delete(r.Replacements, member) }},
		{"replacement still being placed", func(r *Registration) {
			r.Replacements[member] = Replacement{Previous: old, Request: current.ID, Stage: ReplacingPane}
		}},
		{"different request", func(r *Registration) {
			r.Replacements[member] = Replacement{Previous: old, Request: "another", Stage: CleanupPending}
		}},
		{"old pane registered to another member", func(r *Registration) {
			r.Invocations["another"] = Invocation{Label: "another", ID: "another", Pane: old.Pane, Window: old.Window}
		}},
		{"different current pane", func(r *Registration) {
			i := current
			i.Pane = "different-pane"
			r.Invocations[member] = i
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := base.clone()
			tc.change(&r)
			if Restore(r).OwnsPendingCleanup(pending[0]) {
				t.Fatal("a stale cleanup can close the old pane")
			}
		})
	}
}

func TestPendingCleanupSettlesOnlyAConfirmedClose(t *testing.T) {
	const label = "demo-lead"
	old := Invocation{Label: label, ID: "old", Pane: "previous", Window: "tab"}
	current := Invocation{Label: label, ID: "new", Pane: "current", Window: "tab"}
	launch := Restore(Registration{Ref: "demo", Invocations: map[string]Invocation{label: current},
		Replacements: map[string]Replacement{label: {Previous: old, Request: current.ID, Stage: CleanupPending}}})
	cleanup := launch.PendingCleanups()[0]
	for _, result := range []PaneCloseResult{PaneStillVisible, CloseUnreadable, CloseRefused, CloseTimedOut} {
		if done, err := launch.SettlePendingCleanup(cleanup, result); done || err != nil || !launch.OwnsPendingCleanup(cleanup) {
			t.Fatalf("result %v settled a cleanup: %v, %v", result, done, err)
		}
	}
	if done, err := launch.SettlePendingCleanup(cleanup, Closed); !done || err != nil || launch.OwnsPendingCleanup(cleanup) {
		t.Fatalf("confirmed close left the cleanup pending: %v, %v", done, err)
	}
}
