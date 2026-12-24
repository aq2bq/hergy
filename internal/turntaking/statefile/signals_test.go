package statefile

import (
	"path/filepath"
	"testing"
	"time"
)

func TestSignalsAreTakenOldestFirstAndOnce(t *testing.T) {
	dir := SignalDir(t.TempDir(), "demo")
	if got, err := TakeSignals(dir); err != nil || len(got) != 0 {
		t.Fatalf("TakeSignals(no dir) = %v, %v", got, err)
	}
	for i, sig := range []Signal{
		{Member: "lead", At: at.Add(2 * time.Second), Text: "second", Source: "claude"},
		{Member: "dev", At: at, Text: "first", Source: "codex"},
	} {
		if err := WriteSignal(dir, sig); err != nil {
			t.Fatalf("WriteSignal %d: %v", i, err)
		}
	}
	got, err := TakeSignals(dir)
	if err != nil || len(got) != 2 || got[0].Text != "first" || got[1].Text != "second" || got[1].Source != "claude" {
		t.Fatalf("TakeSignals = %+v, %v; want first then second", got, err)
	}
	if again, err := TakeSignals(dir); err != nil || len(again) != 0 {
		t.Fatalf("TakeSignals again = %+v, %v; want none", again, err)
	}
	if _, err := TakeSignals(filepath.Join(dir, "nope")); err != nil {
		t.Fatal(err)
	}
}
