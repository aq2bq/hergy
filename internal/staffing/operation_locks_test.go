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
		if busy, ok := errors.AsType[*OperationBusy](err); !ok || busy.Team != name {
			t.Errorf("%s was not reserved: %v", name, err)
		}
	}
	locks.CancelTeam("second")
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
