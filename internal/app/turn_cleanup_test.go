package app

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/app/teststate"
	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/rexclient/rexid"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter/rexdriver"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
	"github.com/aq2bq/hergy/internal/turntaking"
	turnrex "github.com/aq2bq/hergy/internal/turntaking/rexadapter"
	turnfile "github.com/aq2bq/hergy/internal/turntaking/statefile"
)

type cleanupWatcherFixture struct {
	*turnsFixture
	root         string
	registration string
	old, current staffingfile.RexAttempt
}

func newCleanupWatcherFixture(t *testing.T) cleanupWatcherFixture {
	t.Helper()
	f := newTurnsFixture(t)
	root := teststate.RexLaunch(t)
	store, err := staffingfile.Open()
	if err != nil {
		t.Fatal(err)
	}
	project := projectPath(t.TempDir())
	gen, err := store.Begin(f.w.team, staffingfile.LaunchInputs{Definition: fixtureDefinitionName(),
		Project: project, TeamYAML: project, Workspace: staffingfile.Workspace{ID: teststate.LaunchSession}})
	if err != nil {
		t.Fatal(err)
	}
	f.w.generation = gen
	kind := agentkind.FromProfile("codex")
	old, err := store.NewRexAttempt(f.w.team, gen, "demo-lead", kind)
	if err != nil {
		t.Fatal(err)
	}
	window, err := rexid.ParseWindow("window:01a27827-3a5c-74e5-a45d-90b85942a5e0")
	if err != nil {
		t.Fatal(err)
	}
	place := func(attempt staffingfile.RexAttempt, id string) staffingfile.RexAttempt {
		t.Helper()
		block, err := rexid.ParseBlock(id)
		if err != nil {
			t.Fatal(err)
		}
		if err := store.PlaceRexAttempt(f.w.team, gen, attempt, window, block); err != nil {
			t.Fatal(err)
		}
		attempt.BlockID, attempt.WindowID = id, window.String()
		writeFile(t, filepath.Join(root, id), "demo-lead "+window.String()+"\n")
		return attempt
	}
	writeFile(t, filepath.Join(root, window.String()), "demo\n")
	old = place(old, "block:01a27827-3a33-7c5c-b1d2-efc82d98023c")
	current, err := store.ReplaceRexAttempt(f.w.team, gen, old, kind)
	if err != nil {
		t.Fatal(err)
	}
	current = place(current, "block:01a27827-3a33-7c5c-b1d2-efc82d98023d")
	result, err := store.ReplacementClosed(f.w.team, gen, current, false)
	if err != nil || !result.Valid() || result.Replacement().Stage != staffing.CleanupPending {
		t.Fatalf("saved replacement = %+v, %v", result, err)
	}
	writeFile(t, filepath.Join(root, current.BlockID+".process"), `{"foreground":{"pid":32,"name":"codex"}}`)
	writeFile(t, filepath.Join(root, current.BlockID+".status"),
		`{"records":[{"app":"codex","owner":{"pid":32,"name":"codex"},"state":"idle"}]}`)
	f.w.out = turnfile.StampLog(f.out, f.w.clock)
	return cleanupWatcherFixture{turnsFixture: f, root: root, registration: store.Path(f.w.team), old: old, current: current}
}

func (f cleanupWatcherFixture) watch(t *testing.T, afterDraw func() bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	f.w.band = turnrex.NewBand(f.w.team.String(), func() int { return 120 }, afterWatcherDraw(func() {
		if !afterDraw() {
			cancel()
			return
		}
		// Trigger another iteration through the real file subscription.
		registration := readFile(t, f.registration)
		writeFile(t, f.registration, registration+"\n")
	}))
	current := teamState(t, "demo")
	driver, err := rexdriver.OpenLaunch(ctx, current.Staffing())
	if err != nil {
		t.Fatal(err)
	}
	f.w.terminal = driver
	if err := f.w.watchRex(ctx, driver); err != nil {
		t.Fatal(err)
	}
	if ctx.Err() != context.Canceled {
		t.Fatalf("watcher did not finish the requested observations: %v; %s", ctx.Err(), f.out)
	}
	team := f.w.watch.Team()
	if team == nil {
		t.Fatalf("watcher did not read the team: %s", f.out)
	}
	member := team.NamedMember("lead")
	if member == nil || member.Agent() == nil || member.Agent().Ref().ID != staffing.InvocationID(f.current.ID) ||
		member.Agent().Readiness() != turntaking.Idle {
		t.Fatalf("watcher did not read the replacement: %s", f.out)
	}
}

// The band prefixes each completed draw with the home-cursor sequence.
type afterWatcherDraw func()

func (callback afterWatcherDraw) Write(p []byte) (int, error) {
	if bytes.HasPrefix(p, []byte("\x1b[H")) {
		callback()
	}
	return len(p), nil
}

func TestWatcherLeavesUnsafeCleanupPendingPaneOpen(t *testing.T) {
	for _, status := range []string{"working", "idle", "done", "unrecognized"} {
		t.Run(status, func(t *testing.T) {
			f := newCleanupWatcherFixture(t)
			oldPath := filepath.Join(f.root, f.old.BlockID)
			writeFile(t, oldPath+".process", `{"foreground":{"pid":31,"name":"codex"}}`)
			writeFile(t, oldPath+".status", fmt.Sprintf(`{"records":[{"app":"codex","owner":{"pid":31,"name":"codex"},"state":%q}]}`, status))
			f.watch(t, func() bool { return false })
			saved := teamState(t, "demo").Staffing().Registration().Replacements[f.old.Label]
			if got := calls(t, filepath.Join(f.root, "calls")); got != "" {
				t.Fatalf("watcher made a Rex write for a live old pane: %q", got)
			}
			if _, err := os.Stat(oldPath); err != nil || saved.Stage != staffing.CleanupPending || string(saved.Previous.Pane) != f.old.BlockID {
				t.Fatalf("watcher lost the live pane or its pending cleanup: %+v, %v", saved, err)
			}
		})
	}
}

func TestWatcherLogsCleanupChangesWithOriginalError(t *testing.T) {
	f := newCleanupWatcherFixture(t)
	oldPath := filepath.Join(f.root, f.old.BlockID)
	writeFile(t, oldPath+".process", `{"last_exit":{"exit_code":0}}`)
	writeFile(t, oldPath+".status", `{"records":[]}`)
	refusal := filepath.Join(f.root, "fail-close")
	writeFile(t, refusal, f.old.BlockID+"\n")
	command := filepath.Join(f.root, "rex")
	writeFile(t, command, strings.ReplaceAll(readFile(t, command), "fixture close refused", "process started during close"))

	closeCall := "close " + f.old.BlockID + "\n"
	cleanupLine := f.now.Format("15:04:05") + " staffing: pane cleanup"
	var ticks int
	f.watch(t, func() bool {
		ticks++
		current := teamState(t, "demo").Staffing().Registration()
		log := f.out.String()
		if current.Invocations[f.old.Label].ID != staffing.InvocationID(f.current.ID) {
			t.Fatalf("cleanup changed the current invocation: %+v", current.Invocations[f.old.Label])
		}
		if got := calls(t, filepath.Join(f.root, "calls")); got != strings.Repeat(closeCall, min(ticks, 3)) {
			t.Fatalf("observation %d made unexpected Rex calls: %q", ticks, got)
		}
		switch ticks {
		case 1, 2:
			if saved := current.Replacements[f.old.Label]; saved.Stage != staffing.CleanupPending {
				t.Fatalf("a failed close lost the pending replacement: %+v", saved)
			}
			if strings.Count(log, cleanupLine) != 1 || !strings.Contains(log, "process started during close") {
				t.Fatalf("observation %d did not log one failure with the original error text: %q", ticks, log)
			}
			if ticks == 2 {
				if err := os.Remove(refusal); err != nil {
					t.Fatal(err)
				}
			}
		case 3, 4:
			if _, ok := current.Replacements[f.old.Label]; ok {
				t.Fatal("successful cleanup left a pending replacement")
			}
			if _, err := os.Stat(oldPath); !os.IsNotExist(err) {
				t.Fatalf("old pane still on Rex: %v", err)
			}
			if strings.Count(log, cleanupLine) != 2 || !strings.Contains(log, " complete\n") {
				t.Fatalf("cleanup completion was absent or repeated: %q", log)
			}
		}
		return ticks < 4
	})
}
