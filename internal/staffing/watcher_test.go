package staffing

import (
	"errors"
	"testing"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
)

func TestWatcherRegistrationRejectsConflictingRequests(t *testing.T) {
	launch := Restore(Registration{Ref: "launch", Instance: "demo"})
	const label = "demo-turns"
	const first WatcherRef = "watcher-one"
	const second WatcherRef = "watcher-two"

	if _, err := launch.Stage("demo-lead", "lead", agentkind.FromProfile("codex"), ConversationSelection{}); err != nil {
		t.Fatal(err)
	}
	if err := launch.StageWatcher("demo-lead", first); !errors.Is(err, ErrRunChanged) {
		t.Fatalf("watcher colliding with a member: %v", err)
	}
	if err := launch.StageWatcher(label, ""); !errors.Is(err, ErrRunChanged) {
		t.Fatalf("empty watcher reference: %v", err)
	}
	if _, ok := launch.Watcher(); ok {
		t.Fatal("a refused request registered a watcher")
	}

	if err := launch.StageWatcher(label, first); err != nil {
		t.Fatal(err)
	}
	if err := launch.StageWatcher(label, second); !errors.Is(err, ErrRunChanged) {
		t.Fatalf("second watcher request: %v", err)
	}
	if err := launch.PlaceWatcher(second, "unrelated", "other-window"); !errors.Is(err, ErrRunChanged) {
		t.Fatalf("placement for another request: %v", err)
	}
	if err := launch.CancelWatcher(second); !errors.Is(err, ErrRunChanged) {
		t.Fatalf("cancel for another request: %v", err)
	}
	if got, ok := launch.Watcher(); !ok || got != (WatcherPlacement{Ref: first, Label: label}) {
		t.Fatalf("refused requests changed the pending registration: %+v", got)
	}
	if err := launch.CancelWatcher(first); err != nil {
		t.Fatal(err)
	}
	if _, ok := launch.Watcher(); ok {
		t.Fatal("cancel left an unplaced watcher registered")
	}

	if err := launch.StageWatcher(label, second); err != nil {
		t.Fatal(err)
	}
	if err := launch.PlaceWatcher(second, "watcher-pane", "watcher-window"); err != nil {
		t.Fatal(err)
	}
	if err := launch.PlaceWatcher(first, "unrelated", "other-window"); !errors.Is(err, ErrRunChanged) {
		t.Fatalf("placement from the canceled request: %v", err)
	}
	if err := launch.CancelWatcher(second); !errors.Is(err, ErrRunChanged) {
		t.Fatalf("cancel for a placed watcher: %v", err)
	}
	want := WatcherPlacement{Ref: second, Label: label, Pane: "watcher-pane", Window: "watcher-window"}
	if got, ok := launch.Watcher(); !ok || got != want {
		t.Fatalf("refused operations changed the placed watcher: %+v, want %+v", got, want)
	}
}
