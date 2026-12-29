package app

import (
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/recovery"
	recoveryfile "github.com/aq2bq/hergy/internal/recovery/statefile"
	"github.com/aq2bq/hergy/internal/rexclient/rexid"
	"github.com/aq2bq/hergy/internal/staffing"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
	"github.com/aq2bq/hergy/internal/turntaking"
	turnfile "github.com/aq2bq/hergy/internal/turntaking/statefile"
)

func TestInboxWatcherKeepsMessageUntilSavedDeliveryAndDeduplicatesOnRestart(t *testing.T) {
	f := newTurnsFixture(t)
	f.register(t)
	f.w.inbox = turnfile.InboxDir(filepath.Dir(f.w.watch.Path), "demo")
	t.Cleanup(f.w.closeInbox)
	f.w.terminal = &watcherPrompt{}
	f.set("demo-lead", "working", 1)
	f.w.tick()
	var addr staffing.TeamAddress
	if err := addr.UnmarshalText([]byte("@audit")); err != nil {
		t.Fatal(err)
	}
	input := turntaking.TeamMessage{Address: addr, Sender: staffing.MemberRef{Launch: "audit-launch", Name: "audit-writer"},
		Recipient: f.w.watch.Instance().NamedMember("lead").Ref(), At: f.now, Text: "report"}
	write := func() {
		t.Helper()
		if err := turnfile.WriteInbox(f.w.inbox, input); err != nil {
			t.Fatal(err)
		}
	}
	expect := func(count int, state turntaking.InboxState) {
		t.Helper()
		saved, _, err := turnfile.ReadInstance(f.w.watch.Path)
		if err != nil || saved == nil || saved.TeamMessageState(input) != state {
			t.Fatalf("checkpoint does not have inbox state %v: %v", state, err)
		}
		items, err := turnfile.ReadInbox(f.w.inbox)
		if err != nil || len(items) != count {
			t.Fatalf("inbox = %v, err = %v; want %d items", items, err, count)
		}
	}
	write()
	f.w.tick()
	expect(1, turntaking.InboxPending)
	f.now = f.now.Add(time.Second)
	f.set("demo-lead", "blocked", 2)
	f.w.tick()
	expect(1, turntaking.InboxPending)
	f.w.closeInbox()
	f.w.recovery = &turnRecovery{watch: &recoveryfile.Watch{Record: recovery.Record{
		Generation: f.w.generation, Instance: "instance",
		Members: map[string]recovery.Phase{"demo-lead": {State: recovery.CheckingPhase{}}},
	}}}
	f.now = f.now.Add(time.Second)
	f.set("demo-lead", "idle", 3)
	f.w.tick()
	expect(1, turntaking.InboxPending)
	if got := f.w.terminal.(*watcherPrompt).deliveries; len(got) != 0 {
		t.Fatalf("delivered before the recipient was available: %v", got)
	}
	f.w.recovery = nil
	f.w.tick()
	expect(0, turntaking.InboxFinished)
	write()
	f.w.closeInbox()
	f.w.tick()
	expect(0, turntaking.InboxFinished)
	if got := f.w.terminal.(*watcherPrompt).deliveries; len(got) != 1 || got[0] != "report" {
		t.Fatalf("deliveries = %v", got)
	}
}

func TestInboxWatcherDeliversOnceAndKeepsFileUntilReceipt(t *testing.T) {
	for _, tc := range []struct {
		name, kind             string
		nudged, restart, grace bool
	}{
		{name: "already done", kind: "codex"},
		{name: "after a nudge", kind: "codex", nudged: true},
		{name: "after watcher restart", kind: "codex", restart: true},
		{name: "after reported done grace", kind: "agy", grace: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newTurnsFixture(t)
			attempt := f.registerKind(t, tc.kind, true)
			w := f.w
			w.inbox = turnfile.InboxDir(filepath.Dir(w.watch.Path), "demo")
			t.Cleanup(func() { w.closeInbox() })
			set := func(status string, seq int) {
				f.now = f.now.Add(time.Second)
				f.set("demo-lead", status, seq)
				f.agents[0].Kind, f.agents[0].StatusAt = agentkind.FromRecord(tc.kind), f.now
			}
			set("done", 1)
			w.tick()
			if tc.nudged || tc.restart || tc.grace {
				// A nudge has no watcher note. The watcher sees the new working report.
				set("working", 2)
				w.tick()
			}
			input := turntaking.TeamMessage{
				Sender:    staffing.MemberRef{Launch: "audit", Name: "audit-writer"},
				Recipient: w.watch.Instance().NamedMember("lead").Ref(),
				At:        f.now, Text: "report",
			}
			expect := func(state turntaking.InboxState, files int) {
				t.Helper()
				saved, _, err := turnfile.ReadInstance(w.watch.Path)
				if err != nil || saved == nil || saved.TeamMessageState(input) != state {
					t.Fatalf("checkpoint does not have inbox state %v: %v", state, err)
				}
				items, err := turnfile.ReadInbox(w.inbox)
				if err != nil || len(items) != files {
					t.Fatalf("inbox = %v, %v; want %d files", items, err, files)
				}
			}
			prompt := &watcherPrompt{beforeDelivery: func() { expect(turntaking.InboxPending, 1) }}
			w.terminal = prompt
			if err := turnfile.WriteInbox(w.inbox, input); err != nil {
				t.Fatal(err)
			}
			w.tick()
			if tc.nudged || tc.restart || tc.grace {
				expect(turntaking.InboxPending, 1)
				if len(prompt.deliveries) != 0 {
					t.Fatalf("delivered while working: %v", prompt.deliveries)
				}
			}
			if tc.restart {
				w.closeInbox()
				next := newTurnWatcher(w.team, w.graph, prompt, w.watch.Path, w.out)
				next.inbox, next.generation, next.read, next.clock = w.inbox, w.generation, w.read, w.clock
				w = next
			}
			if tc.nudged {
				if err := turnfile.WriteSignal(w.signals, turnfile.Signal{Member: "lead", At: f.now.Add(time.Second),
					Source: tc.kind, Generation: w.generation.String(), Attempt: attempt.ID, Block: attempt.BlockID}); err != nil {
					t.Fatal(err)
				}
			}
			if tc.nudged || tc.restart || tc.grace {
				set("done", 3)
				w.tick()
			}
			if tc.grace {
				expect(turntaking.InboxPending, 1)
				if len(prompt.deliveries) != 0 {
					t.Fatalf("delivered during the grace period: %v", prompt.deliveries)
				}
				f.now = f.now.Add(turntaking.SignalGrace)
				w.tick()
			}
			expect(turntaking.InboxFinished, 0)
			w.tick()
			if !slices.Equal(prompt.deliveries, []i18n.AgentText{"report"}) {
				t.Fatalf("deliveries = %v, want one report", prompt.deliveries)
			}
		})
	}
}

func TestInboxWatcherTakesOverWithoutDeliveringBeforeSave(t *testing.T) {
	f := newTurnsFixture(t)
	f.register(t)
	f.w.inbox = turnfile.InboxDir(filepath.Dir(f.w.watch.Path), "demo")
	t.Cleanup(f.w.closeInbox)
	prompt := &watcherPrompt{}
	f.w.terminal = prompt
	f.set("demo-lead", "idle", 1)
	f.w.tick()
	recipient := f.w.watch.Instance().NamedMember("lead").Ref()
	stale, err := turntaking.Restore(f.w.watch.Instance().Record())
	if err != nil {
		t.Fatal(err)
	}
	f.w.closeInbox()
	lease, err := turnfile.TryWatchInbox(f.w.inbox)
	if err != nil || lease == nil {
		t.Fatalf("claim other watcher lease: %v", err)
	}
	t.Cleanup(func() { _ = lease.Close() })
	input := turntaking.TeamMessage{Sender: staffing.MemberRef{Launch: "audit", Name: "audit-writer"},
		Recipient: recipient, At: f.now, Text: "pending message"}
	if err := turnfile.WriteInbox(f.w.inbox, input); err != nil {
		t.Fatal(err)
	}
	f.w.tick()
	if w := f.w.watch.Instance().TeamMessageState(input); w != turntaking.InboxMissing || len(prompt.deliveries) != 0 {
		t.Fatalf("non-owner consumed the inbox: state=%v, deliveries=%v", w, prompt.deliveries)
	}
	if err := lease.Close(); err != nil {
		t.Fatal(err)
	}
	// First let the new owner refresh from the previous watcher's checkpoint
	// while the recipient is working, so no delivery has happened.
	f.now = f.now.Add(time.Second)
	f.set("demo-lead", "working", 2)
	f.w.tick()
	if f.w.inboxLock == nil || len(prompt.deliveries) != 0 {
		t.Fatalf("takeover before stopped: deliveries=%v", prompt.deliveries)
	}
	// Another watcher saves its earlier model before this reader stops.
	if err := turnfile.Write(f.w.watch.Path, "demo", stale); err != nil {
		t.Fatal(err)
	}
	f.w.closeInbox()
	f.w.tick()
	if state := f.w.watch.Instance().TeamMessageState(input); state != turntaking.InboxPending {
		t.Fatalf("takeover lost a message after a stale checkpoint write: %v", state)
	}
	if err := turnfile.WriteInbox(f.w.inbox, turntaking.TeamMessage{
		Sender: input.Sender, Recipient: input.Recipient, At: f.now, Text: "another message",
	}); err != nil {
		t.Fatal(err)
	}
	statePath := f.w.watch.Path
	f.w.watch.Path = t.TempDir()
	f.now = f.now.Add(time.Second)
	f.set("demo-lead", "idle", 3)
	f.w.tick()
	items, err := turnfile.ReadInbox(f.w.inbox)
	if err != nil || len(items) != 2 || len(prompt.deliveries) != 0 {
		t.Fatalf("failed save consumed inbox: items=%v, deliveries=%v, err=%v", items, prompt.deliveries, err)
	}
	f.w.watch.Path = statePath
	f.w.tick()
	if len(prompt.deliveries) != 1 || prompt.deliveries[0] != "pending message\n\nanother message" {
		t.Fatalf("deliveries after recovery from failed save: %v", prompt.deliveries)
	}
}

func TestInboxWatcherWaitsForPublication(t *testing.T) {
	f := newTurnsFixture(t)
	store, err := staffingfile.Open()
	if err != nil {
		t.Fatal(err)
	}
	project := projectPath(t.TempDir())
	generation, err := store.Reserve(f.w.team, staffingfile.LaunchInputs{
		Template: fixtureTemplateName(), Project: project, TeamYAML: project, Workspace: staffingfile.Workspace{ID: testRexSession},
	}, "", staffing.LaunchDown{})
	if err != nil {
		t.Fatal(err)
	}
	f.w.generation = generation
	a, err := store.NewRexAttempt(f.w.team, generation, "demo-lead", agentkind.FromProfile("codex"))
	if err != nil {
		t.Fatal(err)
	}
	window, _ := rexid.ParseWindow("window:01a27827-3a33-7c5c-b1d2-efc82d98023a")
	pane, _ := rexid.ParseBlock("block:01a27827-3a33-7c5c-b1d2-efc82d98023b")
	if err := store.PlaceRexAttempt(f.w.team, generation, a, window, pane); err != nil {
		t.Fatal(err)
	}
	f.w.inbox = turnfile.InboxDir(filepath.Dir(f.w.watch.Path), "demo")
	t.Cleanup(f.w.closeInbox)
	prompt := &watcherPrompt{}
	f.w.terminal = prompt
	f.set("demo-lead", "idle", 1)
	input := turntaking.TeamMessage{Sender: staffing.MemberRef{Launch: "audit", Name: "audit-writer"},
		Recipient: staffing.MemberRef{Launch: generation, Name: "demo-lead"}, At: f.now, Text: "during startup"}
	if err := turnfile.WriteInbox(f.w.inbox, input); err != nil {
		t.Fatal(err)
	}
	f.w.tick()
	if w := f.w.watch.Instance().TeamMessageState(input); w != turntaking.InboxMissing || len(prompt.deliveries) != 0 {
		t.Fatalf("reserved launch consumed an inbox item: state=%v, deliveries=%v", w, prompt.deliveries)
	}
	if err := store.Publish(f.w.team, generation); err != nil {
		t.Fatal(err)
	}
	f.w.tick()
	if len(prompt.deliveries) != 1 || prompt.deliveries[0] != "during startup" {
		t.Fatalf("deliveries after publication = %v", prompt.deliveries)
	}
}
