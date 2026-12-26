package turntaking

import (
	"slices"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/staffing"
)

func TestCountsSeparatesMembersAndWorkers(t *testing.T) {
	roster := StatusRoster{Members: []StatusObservation{
		{Member: staffing.StatusMember{Name: "member", Live: true}},
		{Member: staffing.StatusMember{Name: "absent worker", Worker: true}},
		{Member: staffing.StatusMember{Name: "live worker", Live: true, Worker: true}},
	}}
	reading := roster.Read(time.Time{})
	if reading.Members != 1 || reading.Workers != 2 {
		t.Fatalf("counts = %d members, %d workers, want 1 and 2", reading.Members, reading.Workers)
	}
}

func TestStatusRosterReadsOnlyLiveMembersAndKeepsLineOrderAndMarks(t *testing.T) {
	first := &StatusSession{ID: "other", Window: "first"}
	later := &StatusSession{ID: "different", Window: "later"}
	minutes := 7
	roster := StatusRoster{Members: []StatusObservation{
		{Member: staffing.StatusMember{Name: "lead", Live: true}, Report: "working", Readiness: Working, UnchangedMinutes: &minutes},
		{Member: staffing.StatusMember{Name: "builder"}, Report: "blocked", Readiness: WaitingForPermission, Session: first},
		{Member: staffing.StatusMember{Name: "reviewer", Live: true}, Report: "error", Readiness: Unknown},
		{Member: staffing.StatusMember{Name: "helper", Live: true, Worker: true}, Report: "blocked", Readiness: WaitingForPermission, Session: later},
	}}
	if got, want := roster.Screens(), []StatusScreen{{Index: 0, Name: "lead"}, {Index: 2, Name: "reviewer"}}; !slices.Equal(got, want) {
		t.Fatalf("status screens = %+v, want %+v", got, want)
	}
	reading := roster.Read(time.Time{})
	if reading.Activity.State() != WaitingAnswer || reading.MovedSession != first {
		t.Fatalf("status summary = %+v", reading)
	}
	if len(reading.Rows) != len(roster.Members) {
		t.Fatalf("status rows = %+v", reading.Rows)
	}
	for i, mark := range []StatusMark{StatusUnchanged, StatusAbsent, StatusReported, StatusPermission} {
		got, observation := reading.Rows[i], roster.Members[i]
		if got.Name != observation.Member.Name || got.Report != observation.Report || got.Mark != mark ||
			got.UnchangedMinutes != observation.UnchangedMinutes || got.Session != observation.Session ||
			got.Live != observation.Member.Live || got.Worker != observation.Member.Worker {
			t.Errorf("status line %d = %+v, want observation %+v with mark %v", i, got, observation, mark)
		}
	}
	roster.Members[3].Readiness = Unknown
	if got := roster.Read(time.Time{}).Activity.State(); got != TeamWorking {
		t.Fatalf("absent member's permission status changed the team to %v", got)
	}
	roster.Watching = true
	roster.Turn = &DisplayReading{OutsideHeld: true, From: "lead"}
	if got := roster.Read(time.Time{}).Activity.State(); got != WaitingTurn {
		t.Fatalf("watched outside handoff = %v, want waiting for the human", got)
	}
}
