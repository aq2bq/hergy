package staffing

import (
	"testing"
	"time"
)

func TestPendingCleanupRequiresTheSameStoppedPaneAtClose(t *testing.T) {
	cleanup := PendingCleanup{Previous: Invocation{Pane: "old-pane"}}
	now := time.Unix(200, 0)
	idle := CleanupObservation{Pane: "old-pane", Owned: true, State: CleanupPaneIdle,
		ForegroundPID: 10, ChildPID: 12, Started: time.Unix(10, 0), LastInput: time.Unix(20, 0), Cwd: "/project"}
	done := idle
	done.State = CleanupPaneDone
	exited := CleanupObservation{Pane: "old-pane", Owned: true, State: CleanupPaneExited}
	for _, read := range []CleanupObservation{idle, done, exited} {
		if allowed, _ := cleanup.CanClose(read, read, now); !allowed {
			t.Fatalf("an unchanged, stopped old pane should close: %+v", read)
		}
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
		{"startup", func(p *CleanupObservation) { p.Started = p.Started.Add(time.Second) }},
		{"last input", func(p *CleanupObservation) { p.LastInput = p.LastInput.Add(time.Second) }},
		{"directory", func(p *CleanupObservation) { p.Cwd = "/another-project" }},
		{"report", func(p *CleanupObservation) { p.ReportedAt = time.Unix(30, 0) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fresh := idle
			tc.change(&fresh)
			if allowed, retryAt := cleanup.CanClose(idle, fresh, now); allowed || !retryAt.IsZero() {
				t.Fatalf("changed observation authorized close: %+v", fresh)
			}
		})
	}

	for _, tc := range []struct {
		name   string
		before CleanupObservation
		change func(*CleanupObservation)
	}{
		{"other pane", idle, func(p *CleanupObservation) { p.Pane = "other-pane" }},
		{"unowned", idle, func(p *CleanupObservation) { p.Owned = false }},
		{"unconfirmed", idle, func(p *CleanupObservation) { p.State = CleanupPaneUnconfirmed }},
		{"missing foreground", idle, func(p *CleanupObservation) { p.ForegroundPID = 0 }},
		{"unknown process start", idle, func(p *CleanupObservation) { p.Started = time.Time{} }},
		{"unknown last input", idle, func(p *CleanupObservation) { p.LastInput = time.Time{} }},
		{"live foreground after exit", exited, func(p *CleanupObservation) { p.ForegroundPID = 10 }},
		{"live child after exit", exited, func(p *CleanupObservation) { p.ChildPID = 12 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			read := tc.before
			tc.change(&read)
			if allowed, retryAt := cleanup.CanClose(read, read, now); allowed || !retryAt.IsZero() {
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

func TestPendingCleanupWaitsAfterInputToAnIdleOrDonePane(t *testing.T) {
	cleanup := PendingCleanup{Previous: Invocation{Pane: "old-pane"}}
	input := time.Unix(200, 0)
	quietAt := input.Add(2 * time.Minute)
	for _, state := range []CleanupPaneState{CleanupPaneIdle, CleanupPaneDone} {
		pane := CleanupObservation{Pane: "old-pane", Owned: true, State: state,
			ForegroundPID: 10, Started: time.Unix(10, 0), LastInput: input}
		if allowed, retryAt := cleanup.CanClose(pane, pane, quietAt.Add(-time.Nanosecond)); allowed || retryAt != quietAt {
			t.Fatalf("state %v before the quiet deadline: close=%t, retry=%v, want a recheck at %v", state, allowed, retryAt, quietAt)
		}
		if allowed, retryAt := cleanup.CanClose(pane, pane, quietAt); !allowed || !retryAt.IsZero() {
			t.Fatalf("state %v at the quiet deadline: close=%t, unexpected retry=%v", state, allowed, retryAt)
		}
	}
}
