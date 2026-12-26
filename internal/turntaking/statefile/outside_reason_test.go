package statefile

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/turntaking"
)

func TestOutsideReasonsKeepLegacyAndCheckpointWire(t *testing.T) {
	at := time.Unix(123, 0).UTC()
	for _, tc := range []struct {
		name   string
		reason turntaking.OutsideReason
		wire   string
	}{
		{"no reason", "", ""},
		{"silent", turntaking.Silent, "silent"},
		{"nobody", turntaking.Nobody, "nobody"},
		{"unclear", turntaking.Unclear, "unclear"},
		{"unanswered", turntaking.Unanswered, "unanswered"},
		{"delivery undelivered", turntaking.DeliveryUndelivered, "undelivered"},
		{"recipient exited", turntaking.RecipientExited, "recipient-exited"},
		{"end unconfirmed", turntaking.EndUnconfirmed, "end-unconfirmed"},
		{"unknown reason in an existing file", turntaking.OutsideReason("older-reason"), "older-reason"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "turns.json")
			old := LegacyState{Instance: "fixture", Holder: "human", From: "human", Why: tc.wire, Since: at}
			if err := WriteLegacy(path, &old); err != nil {
				t.Fatal(err)
			}
			_, legacy, err := ReadInstance(path)
			if err != nil || legacy == nil {
				t.Fatalf("legacy read = %+v, %v", legacy, err)
			}
			legacy.Roster = LegacyRoster{Launch: "launch", Name: "fixture", ReadAt: at}
			teamInstance, err := ImportLegacy(*legacy)
			if err != nil {
				t.Fatal(err)
			}
			record := teamInstance.Record()
			if got := teamInstance.DisplayTurn().Why; got != tc.reason {
				t.Fatalf("legacy reason = %q, want %q", got, tc.reason)
			}
			// A checkpoint carries a reason on log entries as well as the
			// reason observed in an imported display.
			record.Log[0].Reason = tc.reason
			teamInstance, err = turntaking.Restore(record)
			if err != nil {
				t.Fatal(err)
			}
			if err := Write(path, "fixture", teamInstance); err != nil {
				t.Fatal(err)
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var wire struct {
				Why   json.RawMessage `json:"why"`
				Model struct {
					Log []struct {
						Reason *string `json:"Reason"`
						Legacy struct {
							Why *string `json:"Why"`
						} `json:"Legacy"`
					} `json:"Log"`
				} `json:"turntaking"`
			}
			if err := json.Unmarshal(raw, &wire); err != nil {
				t.Fatal(err)
			}
			if tc.wire == "" {
				if len(wire.Why) != 0 {
					t.Fatalf("empty why should be omitted: %s", raw)
				}
			} else {
				want, err := json.Marshal(tc.wire)
				if err != nil || string(wire.Why) != string(want) {
					t.Fatalf("legacy why must be %q: %s", tc.wire, raw)
				}
			}
			if len(wire.Model.Log) != 1 {
				t.Fatalf("expected one saved log entry: %s", raw)
			}
			entry := wire.Model.Log[0]
			if entry.Reason == nil || entry.Legacy.Why == nil || *entry.Reason != tc.wire || *entry.Legacy.Why != tc.wire {
				t.Fatalf("checkpoint reason must be %q: %s", tc.wire, raw)
			}
			restored, legacy, err := ReadInstance(path)
			if err != nil || restored == nil || legacy != nil {
				t.Fatalf("checkpoint read = %v, %+v, %v", restored, legacy, err)
			}
			if restored.DisplayTurn().Why != tc.reason || restored.Record().Log[0].Reason != tc.reason {
				t.Fatalf("checkpoint changed the reason %q", tc.reason)
			}
		})
	}
}
