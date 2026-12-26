package statefile

import (
	"reflect"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/turntaking"
)

func TestImportLegacyAgentRestAndStops(t *testing.T) {
	const name = "dev"
	member := staffing.MemberRef{Launch: "launch", Name: name}
	ref := staffing.AgentRef{Member: member, ID: "invocation", Pane: "pane"}
	started := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	reported := started.Add(time.Second)
	seen := reported.Add(time.Second)
	signal := seen.Add(time.Second)
	rest := LegacyRest{Seq: 7, At: seen, Text: "saved reply"}
	rested := &turntaking.TurnRecord{
		Start: turntaking.LegacyStartInference,
		End: &turntaking.TurnEnd{Route: turntaking.LegacyEndInference, At: seen,
			Stop: &turntaking.ObservedStop{Kind: turntaking.PaneStop, Seq: 7}},
		Reply: "saved reply", LegacyRest: true,
	}
	for _, tc := range []struct {
		name              string
		old               LegacyState
		wantLast          *turntaking.TurnRecord
		wantStop          *turntaking.ObservedStop
		wantCompletedPane *turntaking.ObservedStop
		wantStart         time.Time
		wantSignal        time.Time
	}{
		{
			name: "rest without a hook",
			old: LegacyState{
				Started: map[string]time.Time{name: started},
				Rested:  map[string]LegacyRest{name: rest},
			},
			wantLast: rested, wantStart: started,
		},
		{
			name: "rest with a hook",
			old: LegacyState{
				Rested:   map[string]LegacyRest{name: rest},
				Signaled: map[string]time.Time{name: signal},
			},
			wantLast: rested, wantSignal: signal,
		},
		{
			name: "waiting for a pane stop",
			old: LegacyState{
				Started: map[string]time.Time{name: started},
				Waiting: map[string]LegacyStop{name: {Seq: 9, At: seen}},
			},
			wantStop: &turntaking.ObservedStop{Kind: turntaking.PaneStop, Seq: 9, SeenAt: seen}, wantStart: started,
		},
		{
			name: "waiting for a native done report without a known start",
			old: LegacyState{
				Waiting: map[string]LegacyStop{name: {Seq: 11, At: seen, ReportedAt: reported}},
			},
			wantStop: &turntaking.ObservedStop{Kind: turntaking.ReportedDone, Seq: 11, SeenAt: seen, ReportedAt: reported},
		},
		{
			name: "completed pane stop prevents reopening",
			old: LegacyState{
				Started: map[string]time.Time{name: started},
				Handed:  map[string]int{name: 13},
			},
			wantCompletedPane: &turntaking.ObservedStop{Kind: turntaking.PaneStop, Seq: 13}, wantStart: started,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			old := tc.old
			old.Instance = "demo"
			old.Roster = LegacyRoster{Launch: member.Launch, Name: old.Instance, ReadAt: signal,
				Members: []staffing.Participation{{Label: name, Member: member, Agent: ref}}}
			teamInstance, err := ImportLegacy(old)
			if err != nil {
				t.Fatal(err)
			}
			got := teamInstance.Record().Participations[0].Agent
			if got.LastStart != tc.wantStart || got.LegacySignalAt != tc.wantSignal {
				t.Errorf("start and hook read = %v, %v; want %v, %v", got.LastStart, got.LegacySignalAt, tc.wantStart, tc.wantSignal)
			}
			last := got.Last
			if last != nil {
				if last.Agent != got {
					t.Error("rest is attached to the wrong invocation")
				}
				value := *last
				value.Agent = nil // compare the turn without its back-reference
				last = &value
			}
			if !reflect.DeepEqual(last, tc.wantLast) {
				t.Errorf("last turn = %+v; want %+v", last, tc.wantLast)
			}
			if !reflect.DeepEqual(got.CompletedPane, tc.wantCompletedPane) {
				t.Errorf("completed pane = %+v; want %+v", got.CompletedPane, tc.wantCompletedPane)
			}
			if tc.wantStop == nil {
				if got.Current != nil || got.Stop != nil || got.StopTurn != nil {
					t.Fatal("import reopened a turn without a waiting stop")
				}
				return
			}
			if stop, want := got.Stop, tc.wantStop; stop == nil || stop.Kind != want.Kind ||
				stop.Seq != want.Seq || stop.SeenAt != want.SeenAt || stop.ReportedAt != want.ReportedAt {
				t.Errorf("pending stop = %+v; want %+v", stop, want)
			}
			if got.Current == nil || got.StopTurn != got.Current || got.Current.Agent != got ||
				got.Current.Start != turntaking.LegacyStartInference || got.Current.StartedAt != tc.wantStart || got.Current.End != nil {
				t.Fatalf("waiting stop is not attached to an open inferred turn: %+v", got.Current)
			}
		})
	}
}
