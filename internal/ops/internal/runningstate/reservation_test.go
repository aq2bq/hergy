package runningstate

import "testing"

func TestSecondReservationCannotReplaceFirst(t *testing.T) {
	store, team := At(t.TempDir()), testName(t, "demo")
	first, err := store.Reserve(team, testLaunch(t), Generation{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Reserve(team, testLaunch(t), first); err == nil {
		t.Fatal("second start replaced an in-progress reservation")
	}
	if got := requireState(t, store, team).Generation(); got != first {
		t.Fatalf("registration changed to %s", got.String())
	}
}

func TestLateCleanupCannotRemoveNewGeneration(t *testing.T) {
	store, team := At(t.TempDir()), testName(t, "demo")
	first, err := store.Reserve(team, testLaunch(t), Generation{})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.EndGeneration(team, first); err != nil {
		t.Fatal(err)
	}
	second, err := store.Reserve(team, testLaunch(t), Generation{})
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
