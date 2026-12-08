package sessionlog

import (
	"testing"
	"time"
)

func TestAttemptsKeepTheBoundariesOfRestartsAndWorkerCloses(t *testing.T) {
	first := time.Date(2026, 12, 8, 9, 0, 0, 100_000_000, time.UTC)
	closed := first.Add(time.Minute)
	restarted := first.Add(time.Hour)
	readAt := restarted.Add(time.Minute)
	member := Record{Generation: "here", Herdr: "team-lead", Pane: "%1", Phase: Started, RequestedAt: &first}
	worker := Record{Generation: "here", Herdr: "team-worker", Pane: "%2", Worker: true, Phase: Started, RequestedAt: &first}
	workerClose := worker
	workerClose.Phase, workerClose.At, workerClose.Reason = Closing, closed, Missing
	newMember := member
	newMember.RequestedAt = &restarted
	newWorker := worker
	newWorker.RequestedAt, newWorker.Pane = &restarted, "%3"
	oldClose := member
	oldClose.Phase, oldClose.At = Closing, readAt
	outside := newMember
	outside.Generation = "elsewhere"

	got := Attempts([]Record{member, worker, workerClose, newMember, newWorker, oldClose, outside}, "here")
	want := []time.Time{restarted, closed, readAt, readAt}
	if len(got) != len(want) {
		t.Fatalf("attempts = %d, want %d", len(got), len(want))
	}
	for i, attempt := range got {
		if end := attempt.End(readAt); !end.Equal(want[i]) {
			t.Errorf("attempt %d ended at %v, want %v", i, end, want[i])
		}
	}
	if len(got[1].Observations) != 2 || got[1].Observations[1].Reason != Missing {
		t.Fatalf("worker observations = %+v", got[1].Observations)
	}
}

func TestFailedCloseDoesNotSupplyAnEnd(t *testing.T) {
	start := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	readAt := start.Add(time.Hour)
	began := Record{Generation: "here", Herdr: "team-lead", Pane: "%1", Phase: Started, RequestedAt: &start}
	closed := began
	closed.Phase, closed.At = Closing, start.Add(time.Minute)
	failed := began
	failed.Phase = CloseFailed
	attempt := Attempts([]Record{began, closed, failed}, "here")[0]
	if !attempt.End(time.Time{}).IsZero() || !attempt.End(readAt).Equal(readAt) {
		t.Fatalf("failed close supplied an end: %+v", attempt)
	}
}

func TestUntimedReplacementDoesNotKeepAnOldAttemptLive(t *testing.T) {
	start := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	old := Record{Generation: "here", Herdr: "team-lead", Pane: "%1", Phase: Started, RequestedAt: &start}
	replacement := old
	replacement.RequestedAt = nil
	attempt := Attempts([]Record{old, replacement}, "here")[0]
	if end := attempt.End(start.Add(time.Hour)); !end.IsZero() {
		t.Fatalf("end = %v, want unknown", end)
	}
}
