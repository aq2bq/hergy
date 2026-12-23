package recovery

import (
	"testing"
	"time"
)

func TestRecoveryRecordPersistsOnlyItsGeneration(t *testing.T) {
	dir := t.TempDir()
	var initial Record
	if err := Load(Path(dir, "demo"), &initial); err != nil || initial.Instance != "" {
		t.Fatalf("initial record: %+v, %v", initial, err)
	}
	at := time.Unix(1000, 0).UTC()
	record := Record{Generation: "first", Instance: "old", Members: map[string]Phase{
		"demo-lead": {Kind: Restarting, Since: at, Try: 2, Session: "session"},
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
