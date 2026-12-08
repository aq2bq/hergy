package transcript

import (
	"errors"
	"slices"
	"testing"
	"time"
)

func TestWindowKeepsBothBoundariesAndCountsExclusions(t *testing.T) {
	start := time.Date(2026, 12, 8, 9, 0, 0, 123_000_000, time.FixedZone("JST", 9*60*60))
	end := start.Add(time.Minute)
	window, err := NewWindow(start, end)
	if err != nil {
		t.Fatal(err)
	}

	records := Records{Malformed: 2, NoTimestamp: 1, Events: []Event{
		{At: start.Add(-time.Millisecond), Body: "before launch"},
		{At: start.UTC(), Body: "at launch"},
		{Body: "missing time"},
		{At: end.UTC(), Body: "at close"},
		{At: end.Add(time.Millisecond), Body: "after close observation"},
	}}
	limited, excluded := window.Limit(records)
	if !slices.Equal(limited.Events, []Event{records.Events[1], records.Events[3]}) {
		t.Fatalf("events = %+v", limited.Events)
	}
	if limited.Malformed != 2 || limited.NoTimestamp != 2 || excluded != (Excluded{Before: 1, After: 1}) {
		t.Fatalf("malformed = %d, missing time = %d, outside = %+v", limited.Malformed, limited.NoTimestamp, excluded)
	}
}

func TestWindowRequiresBothBoundaries(t *testing.T) {
	at := time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name       string
		start, end time.Time
		want       error
	}{
		{name: "missing start", end: at, want: ErrMissingStart},
		{name: "missing end", start: at, want: ErrUnknownEnd},
		{name: "end before start", start: at, end: at.Add(-time.Millisecond), want: ErrUnknownEnd},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := NewWindow(tc.start, tc.end); !errors.Is(err, tc.want) {
				t.Fatalf("error = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestWindowOverlapIncludesATouchingBoundary(t *testing.T) {
	at := time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)
	left, err := NewWindow(at, at.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	touching, err := NewWindow(at.Add(time.Second), at.Add(2*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	separate, err := NewWindow(at.Add(time.Second+time.Millisecond), at.Add(2*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if !left.Overlaps(touching) || left.Overlaps(separate) {
		t.Fatal("expected an overlap only at the shared boundary")
	}
}
