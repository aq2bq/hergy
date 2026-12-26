package app

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/app/teststate"
	turnrex "github.com/aq2bq/hergy/internal/turntaking/rexadapter"
)

func TestRexStopSendsASecondEscWhenTheMemberKeepsWorking(t *testing.T) {
	checkRexSecondEscape(t, true)
}

func TestRexStopSaysWhenTwoEscsDidNotStop(t *testing.T) {
	checkRexSecondEscape(t, false)
}

func checkRexSecondEscape(t *testing.T, stopsOnSecond bool) {
	t.Helper()
	newFixture(t)
	mustRun(t, "new", "demo")
	root := teststate.RexLaunch(t)
	env := serveEnv(t)
	startRexTestTeam(t, env, "demo")
	block := testDemoRexBlockID(t, "demo-lead")
	status := filepath.Join(root, block+".status")
	writeFile(t, status, teststate.LaunchStatus("working"))
	writeFile(t, filepath.Join(root, "hold-interrupt"), "")
	trace := filepath.Join(root, "calls")
	before := readFile(t, trace)
	escape := "interrupt " + block + "\n"
	now := fixedOpsTime()
	start := now
	var output strings.Builder
	out, err := StopMember(t.Context(), MemberInput{Env: env, Instance: opsTeam(t, "demo"), Member: "lead",
		Now: func() time.Time { return now },
		Pause: func(d time.Duration) {
			count := strings.Count(strings.TrimPrefix(readFile(t, trace), before), escape)
			elapsed := now.Sub(start)
			if d != 300*time.Millisecond || elapsed >= 6*time.Second ||
				count != 1+int(elapsed/(3*time.Second)) {
				t.Fatalf("pause %s after %s with %d Escapes", d, elapsed, count)
			}
			if stopsOnSecond && count == 2 {
				writeFile(t, status, teststate.LaunchStatus("idle"))
			}
			now = now.Add(d)
		},
		Observe: func(event Event) { output.WriteString(event.Text) },
	})
	if out.Next != "refresh demo-lead --team demo" || strings.TrimPrefix(readFile(t, trace), before) != escape+escape {
		t.Fatalf("stop next = %q, trace = %s", out.Next, readFile(t, trace))
	}
	if stopsOnSecond {
		if err != nil || now.Sub(start) != 3300*time.Millisecond || !strings.Contains(output.String(), "stopped demo-lead\n") {
			t.Fatalf("stop after second Escape = %v after %s: %s", err, now.Sub(start), output.String())
		}
		return
	}
	failure, ok := errors.AsType[turnrex.StopNotStopped](err)
	if !ok || failure.Member != "demo-lead" || !strings.Contains(err.Error(), "demo-lead") ||
		now.Sub(start) != 6*time.Second || strings.Contains(output.String(), "stopped demo-lead") {
		t.Fatalf("stop still working = %v after %s: %s", err, now.Sub(start), output.String())
	}
}
