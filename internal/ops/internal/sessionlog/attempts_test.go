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

func TestDisappearanceEndsAnAttemptBeforeCloseAndRefresh(t *testing.T) {
	start := time.Date(2026, 12, 8, 9, 0, 0, 100_000_000, time.UTC)
	disappeared, closed, restarted := start.Add(time.Minute), start.Add(2*time.Minute), start.Add(time.Hour)
	old := Record{Generation: "here", Herdr: "team-lead", Pane: "%1", Phase: Started, RequestedAt: &start}
	gone, closing, refresh := old, old, old
	gone.Phase, gone.At = Gone, disappeared
	closing.Phase, closing.At = Closing, closed
	refresh.RequestedAt = &restarted
	attempts := Attempts([]Record{old, gone, closing, refresh}, "here")
	if end := attempts[0].End(restarted.Add(time.Minute)); !end.Equal(disappeared) {
		t.Fatalf("attempt ended at %v, want disappearance at %v", end, disappeared)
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

func TestPendingStartBlocksObservationOfTheSamePane(t *testing.T) {
	from := time.Date(2026, 12, 8, 9, 0, 0, 100_000_000, time.UTC)
	restart := from.Add(time.Minute)
	old := Record{Generation: "here", Herdr: "team-lead", Pane: "%1", Kind: "codex", Phase: Started, RequestedAt: &from}
	request := old
	request.Phase, request.RequestedAt = Starting, &restart
	waiting := Attempts([]Record{old, request}, "here")
	if len(waiting) != 1 || waiting[0].canObserveLive() || !waiting[0].End(time.Time{}).Equal(restart) {
		t.Fatalf("unresolved replacement did not end the former attempt: %+v", waiting)
	}
	outcome := request
	outcome.Phase = Started
	for _, reason := range []Reason{Undelivered, StartFailed} {
		outcome.Reason = reason
		got := Attempts([]Record{old, request, outcome}, "here")
		if len(got) != 2 || got[0].canObserveLive() || got[1].canObserveLive() != (reason == Undelivered) {
			t.Fatalf("wrong live owner after outcome %s: %+v", reason, got)
		}
	}
	outcome.Reason = Missing
	incomplete := restart.Add(time.Second)
	unfinished := request
	unfinished.RequestedAt = &incomplete
	got := Attempts([]Record{old, request, unfinished, outcome}, "here")
	if len(got) != 2 || got[1].canObserveLive() {
		t.Fatalf("a different outcome cleared an unresolved request: %+v", got)
	}
}
