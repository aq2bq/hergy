package turntaking

import (
	"testing"
	"time"
)

func TestPlanStopRefusesOwnPaneAndOnlyInterruptsWorking(t *testing.T) {
	for _, readiness := range []Readiness{Unknown, Working, WaitingForPermission, Idle, Done} {
		if got := PlanStop(readiness, "same", "same"); got != StopRefuseSelf {
			t.Errorf("own pane with readiness %v: got %v, want refusal", readiness, got)
		}
		want := StopNothing
		if readiness == Working {
			want = StopSendEscape
		}
		if got := PlanStop(readiness, "caller", "target"); got != want {
			t.Errorf("another pane with readiness %v: got %v, want %v", readiness, got, want)
		}
	}
	if got := PlanStop(Working, "", ""); got != StopSendEscape {
		t.Errorf("absent caller pane: got %v, want to interrupt", got)
	}
}

func TestStopUntilNoLongerWorkingAcceptsUnknownAndPermissionWait(t *testing.T) {
	for _, readiness := range []Readiness{Unknown, WaitingForPermission, Idle, Done} {
		action, wait := StopUntilNoLongerWorking(readiness, 2, time.Time{}, func() time.Time {
			t.Fatal("a member who is no longer working must succeed without checking the deadline")
			return time.Time{}
		})
		if action != StopNoLongerWorking || wait != 0 {
			t.Errorf("readiness %v: got action %v and wait %v, want success", readiness, action, wait)
		}
	}
}

func TestStopUntilNoLongerWorkingWatchesEachEscapeForThreeSeconds(t *testing.T) {
	start := time.Unix(100, 0)
	for _, tc := range []struct {
		label  string
		sent   int
		sentAt time.Time
		at     time.Time
		action StopAction
		wait   time.Duration
	}{
		{"first before deadline", 1, start, start.Add(2999 * time.Millisecond), StopWait, 300 * time.Millisecond},
		{"first at deadline", 1, start, start.Add(3 * time.Second), StopSendEscape, 0},
		{"first after deadline", 1, start, start.Add(4 * time.Second), StopSendEscape, 0},
		{"second before its deadline", 2, start.Add(4 * time.Second), start.Add(6999 * time.Millisecond), StopWait, 300 * time.Millisecond},
		{"second at its deadline", 2, start.Add(4 * time.Second), start.Add(7 * time.Second), StopEscapesExhausted, 0},
		{"second after its deadline", 2, start.Add(4 * time.Second), start.Add(8 * time.Second), StopEscapesExhausted, 0},
	} {
		t.Run(tc.label, func(t *testing.T) {
			action, wait := StopUntilNoLongerWorking(Working, tc.sent, tc.sentAt, func() time.Time { return tc.at })
			if action != tc.action || wait != tc.wait {
				t.Errorf("got action %v and wait %v, want %v and %v", action, wait, tc.action, tc.wait)
			}
		})
	}
}

func TestCanNudgeOnlyIdleOrDone(t *testing.T) {
	for _, tc := range []struct {
		readiness Readiness
		want      bool
	}{
		{Unknown, false}, {Working, false}, {WaitingForPermission, false}, {Idle, true}, {Done, true},
	} {
		if got := CanNudge(tc.readiness); got != tc.want {
			t.Errorf("readiness %v: got %t, want %t", tc.readiness, got, tc.want)
		}
	}
}
