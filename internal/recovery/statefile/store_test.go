package statefile

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/recovery"
)

func TestRecoveryRecordPersistsOnlyItsGeneration(t *testing.T) {
	dir := t.TempDir()
	var initial recovery.Record
	if err := Load(Path(dir, "demo"), &initial); err != nil || initial.Instance != "" {
		t.Fatalf("initial record: %+v, %v", initial, err)
	}
	at := time.Unix(1000, 0).UTC()
	record := recovery.Record{Generation: "first", Instance: "old", Members: map[string]recovery.Phase{
		"demo-lead": {Kind: recovery.Restarting, Since: at, Try: 2, Session: "session"},
	}}
	path := Path(dir, "demo")
	if err := Save(path, record); err != nil {
		t.Fatal(err)
	}
	if err := Load(path, &initial); err != nil {
		t.Fatal(err)
	}
	if !initial.Pending("first", "new", "demo-lead") || initial.Pending("another", "new", "demo-lead") {
		t.Fatalf("pending evaluation of %+v", initial)
	}
	if err := Clear(dir, "demo"); err != nil {
		t.Fatal(err)
	}
	if err := Load(path, &initial); err != nil || initial.Instance != "" {
		t.Fatalf("cleared record: %+v, %v", initial, err)
	}
}

func TestRecoveryLegacyFileKeepsReleaseKeys(t *testing.T) {
	at := time.Date(2026, time.January, 2, 3, 4, 5, 0, time.UTC)
	path := Path(t.TempDir(), "demo")
	record := recovery.Record{
		Generation: "generation", Instance: "server", Since: at,
		Members: map[string]recovery.Phase{
			"demo-lead": {Kind: recovery.Restarting, Since: at, Try: 2, Previous: "original", Session: "conversation"},
		},
		Restarts: []recovery.Restart{{Member: "demo-lead", Session: "conversation", At: at, Try: 2}},
	}
	if err := Save(path, record); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]json.RawMessage
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	var want map[string]json.RawMessage
	const legacy = `{
		"generation": "generation", "instance_id": "server", "since": "2026-01-02T03:04:05Z",
		"members": {"demo-lead": {
			"phase": "restarting", "since": "2026-01-02T03:04:05Z", "try": 2,
			"previous_attempt": "original", "session": "conversation"
		}},
		"restarts": [{"member": "demo-lead", "session": "conversation", "at": "2026-01-02T03:04:05Z", "try": 2}]
	}`
	if err := json.Unmarshal([]byte(legacy), &want); err != nil {
		t.Fatal(err)
	}
	for key, value := range want {
		var actual, expected any
		if err := json.Unmarshal(got[key], &actual); err != nil {
			t.Fatalf("%s: %v", key, err)
		}
		if err := json.Unmarshal(value, &expected); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(actual, expected) {
			t.Errorf("%s = %s, want %s", key, got[key], value)
		}
	}
}
