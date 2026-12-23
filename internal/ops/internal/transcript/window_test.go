package transcript

import (
	"errors"
	"path/filepath"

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

func TestWindowIncludesAgyRowsFromTheLaunchSecond(t *testing.T) {
	second := time.Date(2026, 12, 23, 4, 13, 26, 0, time.UTC)
	window, err := NewWindow(second.Add(228*time.Millisecond), second.Add(700*time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	brain := t.TempDir()
	put(t, filepath.Join(brain, fixtureID, ".system_generated", "logs", "transcript_full.jsonl"), `
{"type":"PLANNER_RESPONSE","created_at":"2026-12-23T04:13:25Z","content":"older response"}
{"type":"USER_INPUT","created_at":"2026-12-23T04:13:26Z","content":"<USER_REQUEST>\nfirst prompt\n</USER_REQUEST>"}
{"type":"PLANNER_RESPONSE","created_at":"2026-12-23T04:13:26Z","content":"first response"}
{"type":"PLANNER_RESPONSE","created_at":"2026-12-23T04:13:27Z","content":"later response"}
`)
	agy, err := ReadAgy(t.Context(), brain, fixtureID)
	if err != nil {
		t.Fatal(err)
	}
	limited, excluded := window.Limit(agy)
	if got := limited.Events; !slices.Equal(got, agy.Events[1:3]) || excluded != (Excluded{Before: 1, After: 1}) {
		t.Errorf("agy events = %+v, excluded = %+v; want first prompt and response only", got, excluded)
	}
	exact, excluded := window.Limit(Records{Events: []Event{{At: second, Body: "exact time"}}})
	if len(exact.Events) != 0 || excluded.Before != 1 {
		t.Errorf("exact timestamp at beginning of second = %+v, excluded = %+v; want before launch", exact.Events, excluded)
	}
}
