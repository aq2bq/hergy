package gycli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// gyToml writes the one gy.toml a test project keeps: its presence is what says
// the project uses gy (設計 5.3).
func gyToml(t *testing.T, dir string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "gy.toml"), []byte("[scopes.common]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// fakeGy writes a fake gy and points HERGY_GY at it, so the
// tests never call the machine's own gy.
func fakeGy(t *testing.T, script string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "gy")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HERGY_GY", path)
}

func TestMissingGyIsSilent(t *testing.T) {
	dir := t.TempDir()
	gyToml(t, dir)
	t.Setenv("HERGY_GY", filepath.Join(dir, "not-here"))
	if _, ok := OpenLedger(dir); ok {
		t.Fatal("OpenLedger with a missing HERGY_GY = true, want no ledger")
	}
}

// TestTheLedgerIsNoLedgerWithoutGyOrConfig covers both ways a project can have
// no ledger available to check (spec-ledger 3).
func TestTheLedgerIsNoLedgerWithoutGyOrConfig(t *testing.T) {
	t.Setenv("HERGY_GY", "")
	t.Setenv("PATH", t.TempDir())
	if _, ok := OpenLedger(t.TempDir()); ok {
		t.Error("OpenLedger without gy = true, want no ledger here")
	}

	fakeGy(t, "exit 0\n")
	if _, ok := OpenLedger(t.TempDir()); ok {
		t.Error("OpenLedger outside a gy project = true, want no ledger here")
	}
}

// TestReadsTheLedgerWrites: with a gy.toml and a gy, every write comes back with
// its writer, its node and its why, and a write with no writer is skipped (the
// rules cannot judge it). The why is what names the write (spec-ledger).
func TestReadsTheLedgerWrites(t *testing.T) {
	dir := t.TempDir()
	gyToml(t, dir)
	fakeGy(t, `if [ "$1" = "list" ]; then
  echo '[{"seq":1,"actor":"hergy-dev-lead","node":"r-1","what":"created","why":"req add r-1"},{"seq":2,"actor":"hergy-dev-designer","node":"r-1","what":"changed","why":"req approve r-1"},{"seq":3,"actor":"","node":"r-2","what":"changed","why":"req done r-2"},{"seq":4,"actor":"hergy-dev-lead","node":"r-3","what":"changed","why":""}]'
  exit 0
fi
`)

	ledger, ok := OpenLedger(dir)
	if !ok {
		t.Fatal("OpenLedger = false, want a ledger here")
	}
	writes, err := ledger.Writes()
	if err != nil {
		t.Fatal(err)
	}
	want := []Write{
		{Actor: "hergy-dev-lead", Node: "r-1", Why: "req add r-1"},
		{Actor: "hergy-dev-designer", Node: "r-1", Why: "req approve r-1"},
	}
	if len(writes) != len(want) {
		t.Fatalf("Writes = %v, want %v", writes, want)
	}
	for i := range want {
		if writes[i] != want[i] {
			t.Errorf("Writes[%d] = %+v, want %+v", i, writes[i], want[i])
		}
	}
}

// TestReadsAQuestionsDecider: the decider of one question comes back, so the
// check can tell a question to a member from a question to the human.
func TestReadsAQuestionsDecider(t *testing.T) {
	dir := t.TempDir()
	gyToml(t, dir)
	fakeGy(t, `if [ "$1" = "show" ]; then
  echo '[{"id":"'"$2"'","data":{"Question":{"decider":"hergy-dev-lead","options":["A one","B two"]}}}]'
  exit 0
fi
`)

	ledger, ok := OpenLedger(dir)
	if !ok {
		t.Fatal("OpenLedger = false, want a ledger here")
	}
	got, err := ledger.Decider("q-1")
	if err != nil {
		t.Fatal(err)
	}
	if got != "hergy-dev-lead" {
		t.Errorf("Decider = %q, want %q", got, "hergy-dev-lead")
	}
}

// TestAnUnreadableLedgerIsAnError: a gy that is there and fails is an error from
// the ledger reads too, so the check says the ledger was not checked rather than
// finding no broken rule (spec-ledger 3).
func TestAnUnreadableLedgerIsAnError(t *testing.T) {
	dir := t.TempDir()
	gyToml(t, dir)
	fakeGy(t, "echo 'boom' >&2\nexit 1\n")

	ledger, ok := OpenLedger(dir)
	if !ok {
		t.Fatal("OpenLedger = false, want a ledger here")
	}
	writes, err := ledger.Writes()
	if err == nil {
		t.Fatalf("Writes = %v, nil; want an error from the failing gy", writes)
	}
	if !strings.Contains(err.Error(), "boom") {
		t.Errorf("the error does not carry what gy said: %v", err)
	}
}
