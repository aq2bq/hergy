package ops

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/ops/internal/runningstate"
	"github.com/aq2bq/hergy/internal/ops/teststate"
)

func TestRexDryWorkerStopAndStoppedTeamCleanup(t *testing.T) {
	f := newFixture(t)
	receiptTeam(t, f)
	root := teststate.RexLaunch(t)
	env := serveEnv(t)
	startRexTestTeam(t, env, "demo")
	in := MemberInput{Env: env, Team: opsTeam(t, "demo"), Timeout: 2000, Now: fixedOpsTime}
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
	if _, stderr, code := run("down", "nowhere"); code == 0 || !strings.Contains(stderr, "neither a running team nor a worker") {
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
	out = mustRun(t, "down", "demo", "--dry")
	if strings.Contains(out, "next:") || !strings.Contains(out, "nothing to close") || readFile(t, trace) != before {
		t.Fatalf("empty registered team dry stop = %s", out)
	}
	r := newActivityRead(env)
	r.now = fixedOpsTime
	result, err := r.Stop("demo")
	if err != nil || result.Closed.Members != 0 || result.Closed.Workers != 0 || readFile(t, trace) != before {
		t.Fatalf("empty registered team stop = %+v, %v", result.Closed, err)
	}
	store, err := runningstate.Open()
	if err != nil {
		t.Fatal(err)
	}
	if _, found, err := store.Read(state.Name()); err != nil || found {
		t.Fatalf("registration after stop: found=%t, err=%v", found, err)
	}
}
