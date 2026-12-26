package app

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/staffing"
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
	addr, err := name.ParseTeamAddress("@audit")
	if err != nil {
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
	f.w.closeInbox()
	f.now = f.now.Add(time.Second)
	f.set("demo-lead", "idle", 2)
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
