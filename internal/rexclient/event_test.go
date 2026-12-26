package rexclient

import "testing"

func TestRexAttachSequenceChecksOnlyEventsAfterReplyFloor(t *testing.T) {
	for _, tc := range []struct {
		name    string
		before  []uint64
		floor   uint64
		wantGap bool
	}{
		{name: "gap covered by snapshot", before: []uint64{2, 5, 6}, floor: 4},
		{name: "ignored frame bridges reply", before: []uint64{5}, floor: 4},
		{name: "missing first event", before: []uint64{6}, floor: 4, wantGap: true},
		{name: "missing event after ignored frame", before: []uint64{5, 7}, floor: 4, wantGap: true},
		{name: "duplicate after reply", before: []uint64{5, 5}, floor: 4, wantGap: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var sequence rexEventSequence
			for _, seq := range tc.before {
				if event, err := sequence.observe(seq, nil); event != nil || err != nil {
					t.Fatalf("observe(%d) = %+v, %v", seq, event, err)
				}
			}
			events, err := sequence.attach(tc.floor)
			if (err != nil) != tc.wantGap || len(events) != 0 {
				t.Fatalf("attach = %v, %v", events, err)
			}
			if !tc.wantGap {
				next := max(tc.floor, tc.before[len(tc.before)-1]) + 1
				view := ViewChanged{Session: receiveSession, Revision: 3}
				if event, err := sequence.observe(next, view); err != nil || event == nil || event.Seq != next || event.Detail != view {
					t.Fatalf("live event = %+v, %v", event, err)
				}
			}
		})
	}
}
