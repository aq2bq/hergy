package app

import (
	"fmt"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/turntaking"
)

func TestAChangedScreenRestartsTheUnchangedClock(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	at := time.Unix(1000, 0)
	row := []turntaking.StatusObservation{
		{Member: staffing.StatusMember{Name: "member", Live: true}, Readiness: turntaking.Working},
		{Member: staffing.StatusMember{Name: "worker", Live: true, Worker: true}, Readiness: turntaking.Working},
	}
	screen := "first"
	read := func(name string) (string, error) {
		if name != "member" {
			err := fmt.Errorf("captured screen for %s", name)
			t.Error(err)
			return "", err
		}
		return screen, nil
	}
	observe := func() {
		observeStatusScreens(turntaking.StatusRoster{Members: row}, read, func() time.Time { return at })
	}
	observe()
	screen = "changed"
	at = at.Add(9 * time.Minute)
	observe()
	if got := row[0].UnchangedMinutes; got != nil {
		t.Fatalf("changed screen duration = %d", *got)
	}
	at = at.Add(2*time.Minute + 59*time.Second)
	observe()
	if got := row[0].UnchangedMinutes; got == nil || *got != 2 {
		t.Fatalf("unchanged screen duration = %v, want 2 minutes", got)
	}
}
