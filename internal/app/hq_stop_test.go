package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"

	"github.com/aq2bq/hergy/internal/app/teststate"
	"github.com/aq2bq/hergy/internal/staffing/statefile/launchlog"
	turnfile "github.com/aq2bq/hergy/internal/turntaking/statefile"
)

func TestRexDryWorkerStopAndStoppedTeamCleanup(t *testing.T) {
	t.Run("with launch history", func(t *testing.T) { checkEmptyTeamStop(t, true) })
	t.Run("without launch history", func(t *testing.T) { checkEmptyTeamStop(t, false) })
}

func checkEmptyTeamStop(t *testing.T, withHistory bool) {
	t.Helper()
	f := newFixture(t)
	receiptTeam(t, f)
	root := teststate.RexLaunch(t)
	env := serveEnv(t)
	startRexTestTeam(t, env, "demo")
	in := MemberInput{Env: env, Instance: opsTeam(t, "demo"), Timeout: 2000, Now: fixedOpsTime}
	if _, err := Hire(t.Context(), HireInput{MemberInput: in, Name: "helper", From: "a", Purpose: "research", Task: "Inspect the outline."}); err != nil {
		t.Fatal(err)
	}
	trace := filepath.Join(root, "calls")
	before := readFile(t, trace)
	out := mustRun(t, "down", "helper", "--dry")
	if !strings.Contains(out, "worker: demo-helper") || !strings.Contains(out, "would close the tab too") || !strings.Contains(out, "would close") ||
		strings.Contains(out, "demo-a: would close") || readFile(t, trace) != before {
		t.Fatalf("worker dry stop = %s", out)
	}
	if _, stderr, code := run("down", "nowhere"); code == 0 || !strings.Contains(stderr, "neither a running team instance nor a worker") {
		t.Fatalf("down nowhere = %d %s", code, stderr)
	}
	state := teamState(t, "demo")
	member, _ := state.RexAttempt("demo-a")
	watcher, _ := state.RexAttempt("demo-turns")
	for _, label := range []string{"demo-a", "demo-b", "demo-c", "demo-helper", "demo-turns"} {
		a, ok := state.RexAttempt(label)
		if !ok {
			t.Fatalf("missing attempt %s", label)
		}
		if err := os.Remove(filepath.Join(root, a.BlockID)); err != nil {
			t.Fatal(err)
		}
	}
	if member.WindowID != watcher.WindowID {
		t.Fatal("fixture watcher moved to another window")
	}
	log, err := launchlog.Open()
	if err != nil {
		t.Fatal(err)
	}
	if records, err := log.Read(); err != nil || len(records) == 0 {
		t.Fatalf("no fixture launch history: %v, %v", records, err)
	}
	if !withHistory {
		if err := os.RemoveAll(log.Dir()); err != nil {
			t.Fatal(err)
		}
	}
	dir := filepath.Join(os.Getenv("XDG_STATE_HOME"), "hergy")
	turn := turnfile.Path(dir, "demo")
	if err := turnfile.WriteLegacy(turn, &turnfile.LegacyState{Instance: "demo", Holder: "a", Since: activityNow}); err != nil {
		t.Fatal(err)
	}
	signal := filepath.Join(turnfile.SignalDir(dir, "demo"), "pending.json")
	tell := filepath.Join(turnfile.TellDir(dir, "demo"), "pending.json")
	writeFile(t, signal, "{}")
	writeFile(t, tell, "{}")
	paths := []string{turn, signal, tell}
	out = mustRun(t, "down", "demo", "--dry")
	if strings.Contains(out, "next:") || !strings.Contains(out, "nothing to close") || readFile(t, trace) != before {
		t.Fatalf("empty registered team dry stop = %s", out)
	}
	for _, path := range paths {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("dry stop changed turn file %s: %v", path, err)
		}
	}
	r := newActivityRead(env)
	r.now = fixedOpsTime
	result, err := r.Down("demo")
	if err != nil || result.Closed.Members != 0 || result.Closed.Workers != 0 || readFile(t, trace) != before {
		t.Fatalf("empty registered team stop = %+v, %v", result.Closed, err)
	}
	if tab := filepath.Join(root, member.WindowID); readFile(t, tab) != "demo\n" {
		t.Fatalf("empty team's window was changed: %s", tab)
	}
	for _, path := range paths {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("turn file %s after screen stop: stat returned %v, want not exist", path, err)
		}
	}
	store, err := staffingfile.Open()
	if err != nil {
		t.Fatal(err)
	}
	if _, found, err := store.Read(state.Name()); err != nil || found {
		t.Fatalf("registration after stop: found=%t, err=%v", found, err)
	}
}
