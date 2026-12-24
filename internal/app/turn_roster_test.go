package app

import (
	"reflect"
	"testing"

	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"

	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"

	"github.com/aq2bq/hergy/internal/app/teststate"
	"github.com/aq2bq/hergy/internal/turntaking"
	turnfile "github.com/aq2bq/hergy/internal/turntaking/statefile"
)

func TestWatcherFirstTickForgetsOldWorkersAndSaves(t *testing.T) {
	f := newTurnsFixture(t)
	f.register(t)
	st := &turnfile.LegacyState{Team: "demo", Holder: "old", Opened: map[string][]turnfile.LegacyOpening{"old": {{By: "lead", At: f.now}}, "builder": {{By: "lead", At: f.now}}}}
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
	if saved == nil || saved.Holder != "human" || saved.Why != string(turntaking.Unanswered) || !reflect.DeepEqual(saved.Waits, []string{"lead → builder"}) {
		t.Fatalf("stale turn survived loading: %+v", saved)
	}
}

func TestWatcherKeepsLiveWorkerBeforeRecordingHire(t *testing.T) {
	f := newTurnsFixture(t)
	f.register(t)
	f.w.read = func() ([]staffingrex.TeamTab, []staffingrex.Agent, bool, error) {
		return []staffingrex.TeamTab{{ID: "tw", Label: fixtureSeen("worker:demo/worker"), Agents: fixtureSeenList([]string{"demo-worker"})}}, f.agents, true, nil
	}
	f.set("demo-worker", "working", 1)
	f.tell(t, "worker")
	f.w.tick()
	f.w.tick()
	if f.w.display().Holder != "worker" || !reflect.DeepEqual(f.w.display().Waits, []string{"lead → worker"}) {
		t.Fatalf("live worker's tell was lost: %+v", f.w.display())
	}
	f.agents = nil
	f.w.tick()
	if f.w.display().Holder != "human" || len(f.w.display().Waits) != 0 {
		t.Fatalf("departed worker survived: %+v", f.w.display())
	}
}

func TestWatcherForgetsStoppedWorkerWithoutAnotherTurn(t *testing.T) {
	f := newTurnsFixture(t)
	f.register(t)
	if err := teststate.Hire("demo", teststate.Worker{Name: "demo-worker", From: "lead"}); err != nil {
		t.Fatal(err)
	}
	f.tell(t, "worker")
	f.w.tick()
	if len(f.w.display().Waits) != 1 {
		t.Fatal("worker's opening missing before stop")
	}
	store, err := staffingfile.Open()
	if err != nil {
		t.Fatal(err)
	}
	run, _, err := store.Read(fixtureDemoTeam())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.RemoveWorker(fixtureDemoTeam(), run.Generation(), "demo-worker"); err != nil {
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
	if err := turnfile.WriteLegacy(f.w.watch.Path, &turnfile.LegacyState{Team: "demo", Holder: "human", Opened: map[string][]turnfile.LegacyOpening{"old": {{By: "lead", At: f.now}}}}); err != nil {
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
