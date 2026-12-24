package statefile

import (
	"errors"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/rexclient/rexid"
	"github.com/aq2bq/hergy/internal/staffing"
)

func TestSecondReservationCannotReplaceFirst(t *testing.T) {
	store, team := At(t.TempDir()), testName(t, "demo")
	first, err := store.Reserve(team, testLaunch(t), "", staffing.LaunchDown{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Reserve(team, testLaunch(t), first, staffing.LaunchDown{}); !errors.Is(err, ErrReserved) {
		t.Fatal("second start replaced an in-progress reservation")
	}
	if got := requireState(t, store, team).Generation(); got != first {
		t.Fatalf("registration changed to %s", got.String())
	}
}

func TestLateCleanupCannotRemoveNewGeneration(t *testing.T) {
	store, team := At(t.TempDir()), testName(t, "demo")
	first, err := store.Reserve(team, testLaunch(t), "", staffing.LaunchDown{})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.EndGeneration(team, first); err != nil {
		t.Fatal(err)
	}
	second, err := store.Reserve(team, testLaunch(t), "", staffing.LaunchDown{})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.EndGeneration(team, first); err != nil {
		t.Fatal(err)
	}
	if got := requireState(t, store, team).Generation(); got != second {
		t.Fatalf("lost the later registration %s", second.String())
	}
}

func TestReservationRechecksThePublishedLaunchAfterPaneObservation(t *testing.T) {
	store, team := At(t.TempDir()), testName(t, "demo")
	facts := testLaunch(t)
	generation, err := store.Begin(team, facts)
	if err != nil {
		t.Fatal(err)
	}
	plan := requireState(t, store, team).Staffing().PlanDown()
	beforePlacement, _ := plan.CheckClosed(nil, time.Time{}, time.Time{})

	attempt, err := store.NewRexAttempt(team, generation, "demo-lead", agentkind.FromProfile("codex"))
	if err != nil {
		t.Fatal(err)
	}
	window, _ := rexid.ParseWindow("window:01a27827-3a33-7c5c-b1d2-efc82d98023c")
	block, _ := rexid.ParseBlock("block:01a27827-3a33-7c5c-b1d2-efc82d98023c")
	if err := store.PlaceRexAttempt(team, generation, attempt, window, block); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Reserve(team, facts, generation, beforePlacement); !errors.Is(err, ErrReserved) {
		t.Fatalf("reserve after a new placement = %v", err)
	}
	current := requireState(t, store, team)
	if current.Generation() != generation {
		t.Fatalf("generation = %s, want %s", current.Generation(), generation)
	}

	afterDisappearance, _ := current.Staffing().PlanDown().CheckClosed(nil, time.Time{}, time.Time{})
	next, err := store.Reserve(team, facts, generation, afterDisappearance)
	if err != nil {
		t.Fatal(err)
	}
	if current := requireState(t, store, team); current.Generation() != next || !current.Staffing().Reserved() {
		t.Fatalf("did not reserve the name for %s", next)
	}
}
