package app

import (
	"reflect"
	"testing"

	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"

	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/rexclient/rexid"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/turntaking"
	turnfile "github.com/aq2bq/hergy/internal/turntaking/statefile"
)

func TestWatcherFirstTickForgetsOldWorkersAndSaves(t *testing.T) {
	f := newTurnsFixture(t)
	f.register(t)
	st := &turnfile.LegacyState{Instance: "demo", Holder: "old", Opened: map[string][]turnfile.LegacyOpening{"old": {{By: "lead", At: f.now}}, "builder": {{By: "lead", At: f.now}}}}
	if err := turnfile.WriteLegacy(f.w.watch.Path, st); err != nil {
		t.Fatal(err)
	}
	if err := f.w.load(); err != nil {
		t.Fatal(err)
	}
	if f.w.display().Holder != "old" {
		t.Fatal("load forgot a party before reading herdr")
	}
	f.w.tick()
	saved, err := turnfile.ReadDisplay(f.w.watch.Path)
	if err != nil {
		t.Fatal(err)
	}
	if saved == nil || saved.Holder != "human" || saved.Why != turntaking.Unanswered || !reflect.DeepEqual(saved.Waits, []string{"lead → builder"}) {
		t.Fatalf("stale turn survived loading: %+v", saved)
	}
}

func TestWatcherIgnoresAnObservedWorkerWithoutARegisteredStart(t *testing.T) {
	f := newTurnsFixture(t)
	f.register(t)
	f.w.read = func() ([]staffingrex.InstanceTab, []staffingrex.Agent, bool, error) {
		return []staffingrex.InstanceTab{{ID: "tw", Label: fixtureSeen("worker:demo/worker"), Agents: fixtureSeenList([]string{"demo-worker"})}}, f.agents, true, nil
	}
	f.set("demo-worker", "working", 1)
	f.tell(t, "worker")
	f.w.tick()
	if f.w.watch.Instance().NamedMember("worker") != nil || f.w.display().Holder != "human" || len(f.w.display().Waits) != 0 {
		t.Fatalf("observation admitted an unregistered worker: %+v", f.w.display())
	}
}

func TestWatcherForgetsStoppedWorkerWithoutAnotherTurn(t *testing.T) {
	f := newTurnsFixture(t)
	f.register(t)
	store, err := staffingfile.Open()
	if err != nil {
		t.Fatal(err)
	}
	a, err := store.StageHire(f.w.team, f.w.generation, staffing.Hire{Name: "demo-worker", From: "lead", Time: f.now}, agentkind.FromProfile("codex"))
	if err != nil {
		t.Fatal(err)
	}
	window, _ := rexid.ParseWindow("window:01a27827-3a5c-74e5-a45d-90b85942a5e0")
	block, _ := rexid.ParseBlock("block:01a27827-3a33-7c5c-b1d2-efc82d98023e")
	if err := store.PlaceRexAttempt(f.w.team, f.w.generation, a, window, block); err != nil {
		t.Fatal(err)
	}
	f.tell(t, "worker")
	f.w.tick()
	if len(f.w.display().Waits) != 1 {
		t.Fatal("worker's opening missing before stop")
	}
	if err := store.RemoveWorker(f.w.team, f.w.generation, "demo-worker"); err != nil {
		t.Fatal(err)
	}
	f.w.tick()
	saved, err := turnfile.ReadDisplay(f.w.watch.Path)
	if err != nil {
		t.Fatal(err)
	}
	if saved == nil || len(f.w.display().Waits) != 0 || len(saved.Waits) != 0 {
		t.Fatalf("stopped worker still awaited: %+v / %+v", f.w.display(), saved)
	}
}

func TestWatcherKeepsTellAndStateWhenRunCannotBeRead(t *testing.T) {
	f := newTurnsFixture(t)
	f.register(t)
	if err := turnfile.WriteLegacy(f.w.watch.Path, &turnfile.LegacyState{Instance: "demo", Holder: "human", Opened: map[string][]turnfile.LegacyOpening{"old": {{By: "lead", At: f.now}}}}); err != nil {
		t.Fatal(err)
	}
	if err := f.w.load(); err != nil {
		t.Fatal(err)
	}
	store, err := staffingfile.Open()
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, store.Path(fixtureDemoTeam()), "{broken")
	f.tell(t, "builder")
	f.w.tick()
	if !reflect.DeepEqual(f.w.display().Waits, []string{"lead → old"}) {
		t.Fatalf("unreadable run changed the turn state: %+v", f.w.display())
	}
	tells, err := turnfile.TakeTells(f.w.tells)
	if err != nil || len(tells) != 1 || tells[0].To != "builder" {
		t.Fatalf("unreadable run lost the tell: %v, %v", tells, err)
	}
}

func TestWatcherCanFollowARetriedStartAfterCancellation(t *testing.T) {
	f := newTurnsFixture(t)
	f.register(t)
	store, err := staffingfile.Open()
	if err != nil {
		t.Fatal(err)
	}
	const label = "demo-reviewer"
	stage := func() staffingfile.RexAttempt {
		t.Helper()
		attempt, err := store.NewRexAttempt(f.w.team, f.w.generation, label, agentkind.FromProfile("codex"))
		if err != nil {
			t.Fatal(err)
		}
		return attempt
	}

	a := stage()
	f.w.tick()
	team := f.w.watch.Instance()
	pending := team.NamedMember("reviewer")
	if pending == nil || pending.Agent() != nil {
		t.Fatalf("pending participation = %+v", pending)
	}
	if err := store.CancelRexAttempt(f.w.team, f.w.generation, a, staffingfile.RexAttempt{}); err != nil {
		t.Fatal(err)
	}
	f.w.tick()
	if team.NamedMember("reviewer") != nil {
		t.Fatal("canceled start was still participating")
	}

	retry := stage()
	window, _ := rexid.ParseWindow("window:01a27827-3a5c-74e5-a45d-90b85942a5e0")
	block, _ := rexid.ParseBlock("block:01a27827-3a33-7c5c-b1d2-efc82d98023f")
	if err := store.PlaceRexAttempt(f.w.team, f.w.generation, retry, window, block); err != nil {
		t.Fatal(err)
	}
	f.w.tick()
	placed := team.NamedMember("reviewer")
	if placed == nil || placed.Agent() == nil || placed.Agent().Ref().ID != staffing.InvocationID(retry.ID) {
		t.Fatalf("the canceled start excluded the later placement: %+v", placed)
	}
}
