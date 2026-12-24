package status

import (
	"testing"
	"time"
)

func TestRexStatusKeepsStatusWordingAndUnchangedDuration(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	at := time.Unix(1000, 0)
	cases := []struct {
		raw, want string
	}{
		{"working", "working (unchanged for 3 min)"},
		{"blocked", "blocked (waiting for permission)"},
		{"idle", "idle"},
		{"done", "done"},
		{"error", "error"},
		{"", ""},
		{"future-status", "future-status"},
	}
	rows := make([]Row, len(cases))
	for i, tc := range cases {
		rows[i] = Row{Name: "member-" + tc.raw, State: tc.raw, Live: true, Screen: "unchanged"}
	}
	ObserveScreens(rows, func() time.Time { return at })
	ObserveScreens(rows, func() time.Time { return at.Add(3 * time.Minute) })
	for i, row := range rows {
		tc := cases[i]
		if row.State != tc.raw || row.Text() != tc.want {
			t.Errorf("status from %q = raw %q, text %q; want raw %q, text %q", tc.raw, row.State, row.Text(), tc.raw, tc.want)
		}
		if got := row.UnchangedMinutes; (got != nil) != (i == 0) {
			t.Errorf("unexpected unchanged timer for %q: %v", tc.raw, got)
		}
	}
	if got := (Row{State: "blocked", Worker: true}).Text(); got != "not running (worker)" {
		t.Errorf("absent worker = %q, want not running with the worker mark", got)
	}
}

func TestAChangedScreenRestartsTheUnchangedClock(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	at := time.Unix(1000, 0)
	row := []Row{{Name: "member", State: "working", Live: true, Screen: "first"}}
	ObserveScreens(row, func() time.Time { return at })
	row[0].Screen = "changed"
	at = at.Add(9 * time.Minute)
	ObserveScreens(row, func() time.Time { return at })
	if got := row[0].UnchangedMinutes; got != nil {
		t.Fatalf("changed screen duration = %d", *got)
	}
	at = at.Add(2*time.Minute + 59*time.Second)
	ObserveScreens(row, func() time.Time { return at })
	if got := row[0].UnchangedMinutes; got == nil || *got != 2 {
		t.Fatalf("unchanged screen = %q", row[0].Text())
	}
}
