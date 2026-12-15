package turns

import (
	"testing"
	"time"
)

func TestOnlyHooksCanEndTurnsWithoutStopSequence(t *testing.T) {
	st := &State{Team: fixtureSeen("t"), Opened: map[string][]Opening{"dev": {{By: "spec", At: at.Add(-time.Minute)}}}}
	in := Input{Graph: ring(), HookOnly: true, At: at,
		Before: []Agent{{Name: "dev", Status: "working"}},
		Now:    []Agent{{Name: "dev", Status: "idle", Seq: 3}},
		Wrote:  func(string) string { t.Fatal("unexpected pane fallback"); return "" },
	}
	if got := Step(st, in); len(got) != 0 || len(st.Waiting) != 0 {
		t.Fatalf("idle ended a turn: %+v", got)
	}
	in.Before = in.Now
	in.Now = []Agent{{Name: "dev", Status: "idle"}}
	for i := range 2 {
		in.At = in.At.Add(time.Second)
		in.Signals = []Signal{{Member: "dev", At: in.At, Source: "opencode", Text: "spec"}}
		got := Step(st, in)
		if len(got) != 1 || got[0].Route != RouteSignal || got[0].Kind == Dropped {
			t.Fatalf("hook %d with no sequence was lost: %+v", i, got)
		}
	}
}
