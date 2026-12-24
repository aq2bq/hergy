package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/app/teststate"
	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/rexclient/rexfixture"
	"github.com/aq2bq/hergy/internal/rexclient/rexid"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter/rexdriver"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
	"github.com/aq2bq/hergy/internal/turntaking"
	turnrex "github.com/aq2bq/hergy/internal/turntaking/rexadapter"
)

func TestWatcherLeavesCleanupPendingPaneOpen(t *testing.T) {
	f := newTurnsFixture(t)
	root := teststate.RexLaunch(t)
	f.register(t)
	run := teamState(t, "demo")
	old, ok := run.RexAttempt("demo-lead")
	if !ok {
		t.Fatal("fixture did not register the previous pane")
	}
	store, err := staffingfile.Open()
	if err != nil {
		t.Fatal(err)
	}
	next, err := store.ReplaceRexAttempt(f.w.team, f.w.generation, old, agentkind.FromProfile("codex"))
	if err != nil {
		t.Fatal(err)
	}
	window, err := rexid.ParseWindow(old.WindowID)
	if err != nil {
		t.Fatal(err)
	}
	newPane, err := rexid.ParseBlock("block:01a27827-3a33-7c5c-b1d2-efc82d98023d")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.PlaceRexAttempt(f.w.team, f.w.generation, next, window, newPane); err != nil {
		t.Fatal(err)
	}
	next.BlockID = newPane.String()
	result, err := store.ReplacementClosed(f.w.team, f.w.generation, next, false)
	if err != nil || !result.Valid() || result.Replacement().Stage != staffing.CleanupPending {
		t.Fatalf("saved replacement = %+v, %v", result, err)
	}
	oldPath := filepath.Join(root, old.BlockID)
	writeFile(t, filepath.Join(root, old.WindowID), "demo\n")
	writeFile(t, oldPath, "demo-lead "+old.WindowID+"\n")
	writeFile(t, filepath.Join(root, next.BlockID), "demo-lead "+old.WindowID+"\n")
	session := run.Launch().Workspace.ID
	rexfixture.RexSocket(t, func(request rexfixture.RexRequest) string {
		view := func() string {
			return fmt.Sprintf(`{"revision":1,"session_id":%q,"windows":[{"window_id":%q,"label":"demo","layers":[{"blocks":[{"block_id":%q,"label":"demo-lead"},{"block_id":%q,"label":"demo-lead"}]}]}]}`,
				session, old.WindowID, old.BlockID, next.BlockID)
		}
		switch request.Method {
		case "session.attach":
			return `{"view":` + view() + `}`
		case "session.view":
			return view()
		case "server.status":
			return `{"instance_id":"cleanup-fixture"}`
		case "com.superlogical.terminal.process":
			if request.Payload.Block == old.BlockID {
				return `{"last_exit":{"exit_code":0}}`
			}
			return `{"foreground":{"pid":32,"name":"codex"}}`
		case "com.superlogical.terminal.program_status":
			if request.Payload.Block == old.BlockID {
				return `{"records":[]}`
			}
			return `{"records":[{"app":"codex","owner":{"pid":32,"name":"codex"},"state":"idle"}]}`
		default:
			t.Errorf("unexpected Rex request: %s", request.Method)
			return ""
		}
	})

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	f.w.band = turnrex.NewBand(f.w.team.String(), func() int { return 120 }, cancelAfterDraw{cancel: cancel})
	current := teamState(t, "demo")
	driver, err := rexdriver.OpenLaunch(ctx, current.Staffing())
	if err != nil {
		t.Fatal(err)
	}
	f.w.terminal = driver
	if err := f.w.watchRex(ctx, driver); err != nil {
		t.Fatal(err)
	}
	if team := f.w.watch.Team(); team == nil || team.NamedMember("lead") == nil ||
		team.NamedMember("lead").Agent().Ref().ID != staffing.InvocationID(next.ID) ||
		team.NamedMember("lead").Agent().Readiness() != turntaking.Idle {
		t.Fatalf("watcher did not read the replacement: %s", f.out)
	}
	saved := teamState(t, "demo").Staffing().Registration().Replacements[old.Label]
	if got := calls(t, filepath.Join(root, "calls")); got != "" {
		t.Fatalf("watcher made a Rex write: %q", got)
	}
	if _, err := os.Stat(oldPath); err != nil || saved.Stage != staffing.CleanupPending || string(saved.Previous.Pane) != old.BlockID {
		t.Fatalf("watcher lost the old pane or its pending cleanup: %+v, %v", saved, err)
	}
}

// The watcher draws after reading its snapshot and saving any turn changes.
type cancelAfterDraw struct{ cancel context.CancelFunc }

func (w cancelAfterDraw) Write(p []byte) (int, error) {
	w.cancel()
	return len(p), nil
}
