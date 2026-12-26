package staffing

import (
	"context"
	"errors"
	"testing"
)

func TestOperationLocksReserveEveryTeamAndCancelTheWholeOperation(t *testing.T) {
	locks := &OperationLocks{}
	ctx, release, err := locks.Acquire(context.Background(), []string{"first", "second"})
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	for _, name := range []string{"first", "second"} {
		_, _, err := locks.Acquire(context.Background(), []string{name})
		if busy, ok := errors.AsType[*OperationBusy](err); !ok || busy.Instance != name {
			t.Errorf("%s was not reserved: %v", name, err)
		}
	}
	locks.CancelInstance("second")
	if !errors.Is(ctx.Err(), context.Canceled) {
		t.Fatalf("the other team did not cancel the operation: %v", ctx.Err())
	}
	release()
	_, releaseAgain, err := locks.Acquire(context.Background(), []string{"first", "second"})
	if err != nil {
		t.Fatal(err)
	}
	releaseAgain()
}

func TestOperationLocksRefusalDoesNotReserveEarlierTeams(t *testing.T) {
	var locks OperationLocks
	_, release, err := locks.Acquire(t.Context(), []string{"busy"})
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	_, _, err = locks.Acquire(t.Context(), []string{"available", "busy"})
	if err == nil || err.Error() != "team already has an operation: busy" {
		t.Fatalf("multi-team refusal = %v", err)
	}
	_, releaseAvailable, err := locks.Acquire(t.Context(), []string{"available"})
	if err != nil {
		t.Fatalf("refused operation left a reservation: %v", err)
	}
	releaseAvailable()
}
