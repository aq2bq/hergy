package app

import (
	"os/exec"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/source"
	"github.com/aq2bq/hergy/internal/staffing"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
	"github.com/aq2bq/hergy/internal/statefile"
	turnfile "github.com/aq2bq/hergy/internal/turntaking/statefile"
)

func TestTeamRelayChecksRelationshipAndInboxReaderAcrossProjects(t *testing.T) {
	newFixture(t)
	start := func(instance string, block int) staffingfile.Reading {
		t.Helper()
		root := t.TempDir()
		if out, err := exec.Command("git", "-C", root, "init", "-q").CombinedOutput(); err != nil {
			t.Fatalf("git init: %v: %s", err, out)
		}
		t.Chdir(root)
		mustRun(t, "new", "demo")
		seedTopologyRun(t, instance)
		placeTopologyPanes(t, instance, block)
		return teamState(t, instance)
	}
	studio, audit, design := start("studio", 1), start("audit", 10), start("design", 20)
	store, err := staffingfile.Open()
	if err != nil {
		t.Fatal(err)
	}
	dir, err := statefile.DefaultDir()
	if err != nil {
		t.Fatal(err)
	}
	relay := teamRelay{store: store, dir: dir, cat: serveEnv(t).Catalog(source.Disk{})}
	if err := store.Link(staffing.Relation{Kind: staffing.Pair, A: studio.Run(), B: audit.Run()}); err != nil {
		t.Fatal(err)
	}
	entry := func(run staffingfile.Reading) teamEndpoint {
		t.Helper()
		endpoint, err := relay.recipient(run, name.TeamAddress{Instance: run.Name()})
		if err != nil || endpoint.member.Name != run.Name().String()+"-lead" {
			t.Fatalf("entry for %s = %+v, %v", run.Name(), endpoint, err)
		}
		return endpoint
	}
	from, to, unrelated := entry(studio), entry(audit), entry(design)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := relay.deposit(from, unrelated, "blocked", now); err == nil {
		t.Fatal("sent to an unrelated team")
	}
	if items, err := turnfile.ReadInbox(turnfile.InboxDir(dir, design.Name().String())); err != nil || len(items) != 0 {
		t.Fatalf("unrelated inbox = %v, %v", items, err)
	}
	old, err := turnfile.HoldWatcher(dir, audit.Name())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = old.Close() })
	if err := relay.deposit(from, to, "old watcher", now); err == nil {
		t.Fatal("old watcher accepted a team tell")
	}
	inbox := turnfile.InboxDir(dir, audit.Name().String())
	owner, err := turnfile.TryWatchInbox(inbox)
	if err != nil || owner == nil {
		t.Fatalf("inbox lock = %v, %v", owner, err)
	}
	t.Cleanup(func() { _ = owner.Close() })
	if err := relay.deposit(from, to, "report", now); err != nil {
		t.Fatal(err)
	}
	items, err := turnfile.ReadInbox(inbox)
	if err != nil || len(items) != 1 || items[0].Message.Sender != from.member ||
		items[0].Message.Address.String() != "@studio" || items[0].Message.Recipient != to.member {
		t.Fatalf("audit inbox = %v, %v", items, err)
	}
	if err := relay.deposit(to, from, "reply", now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := store.Unlink(studio.Run(), audit.Run()); err != nil {
		t.Fatal(err)
	}
	if err := relay.deposit(to, from, "after unlink", now.Add(2*time.Second)); err == nil {
		t.Fatal("sent an answer after unlink")
	}
}
