package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/recovery"
	"github.com/aq2bq/hergy/internal/rexclient"
	"github.com/aq2bq/hergy/internal/rexclient/rexfixture"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter/rexdriver"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
	turnfile "github.com/aq2bq/hergy/internal/turntaking/statefile"
)

func waitTurnFile(t *testing.T, files *turnfile.Changes) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := files.Wait(ctx, nil, time.Time{}); err != nil {
		t.Fatal(err)
	}
}

func TestRexTurnRecordWithSignalBeforeOrAfterStatus(t *testing.T) {
	var want string
	for _, signalFirst := range []bool{false, true} {
		f := newTurnsFixture(t)
		a := f.register(t)
		registration := filepath.Join(t.TempDir(), "demo.json")
		files, err := turnfile.WatchChanges(registration, f.w.signals, f.w.tells)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = files.Close() })
		f.set("demo-lead", "working", 0)
		f.w.tick()
		f.tell(t, "human")
		waitTurnFile(t, files)
		f.w.tick()
		stop := func() {
			f.set("demo-lead", "done", 0)
			f.w.tick()
		}
		if !signalFirst {
			stop()
		}
		if err := turnfile.WriteSignal(f.w.signals, turnfile.Signal{Member: "lead", At: f.now, Text: "done", Source: "codex", Generation: f.w.generation.String(), Attempt: a.ID, Block: a.BlockID}); err != nil {
			t.Fatal(err)
		}
		waitTurnFile(t, files)
		f.w.tick()
		if signalFirst {
			stop()
		}
		if f.w.display().Holder != "human" || !strings.Contains(f.out.String(), "codex") {
			t.Fatalf("turn not handed to human: %+v\n%s", f.w.display(), f.out)
		}
		if signalFirst && f.out.String() != want {
			t.Fatalf("signal-first log = %q, status-first log = %q", f.out, want)
		}
		want = f.out.String()
	}
}

func TestRexTurnFilesDetectAtomicPlacement(t *testing.T) {
	root := t.TempDir()
	registration := filepath.Join(root, "demo.json")
	files, err := turnfile.WatchChanges(registration)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = files.Close() }()
	temp := filepath.Join(root, ".registration")
	if err := os.WriteFile(temp, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(temp, registration); err != nil {
		t.Fatal(err)
	}
	waitTurnFile(t, files)
}

func TestTurnProcessesUseTheSubscribedRexSnapshot(t *testing.T) {
	f := newTurnsFixture(t)
	f.register(t)
	store, err := staffingfile.Open()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.NewRexAttempt(f.w.team, f.w.generation, "demo-builder", agentkind.FromProfile("codex")); err != nil {
		t.Fatal(err)
	}
	run := teamState(t, "demo")
	lead, ok := run.RexAttempt("demo-lead")
	if !ok {
		t.Fatal("lead invocation is missing")
	}
	session := run.Launch().Workspace.ID
	rexfixture.RexSocket(t, func(request rexfixture.RexRequest) string {
		switch request.Method {
		case "session.attach":
			return fmt.Sprintf(`{"view":{"revision":1,"session_id":%q,"windows":[{"window_id":%q,"label":"demo","layers":[{"blocks":[{"block_id":%q,"label":"demo-lead"}]}]}]}}`,
				session, lead.WindowID, lead.BlockID)
		case "server.status":
			return `{"instance_id":"turn-processes"}`
		case "com.superlogical.terminal.process":
			return `{"foreground":{"pid":7,"name":"codex"}}`
		case "com.superlogical.terminal.program_status":
			return `{"records":[{"app":"codex","owner":{"pid":7,"name":"codex"},"state":"done"}]}`
		default:
			t.Errorf("unexpected Rex request %s", request.Method)
			return ""
		}
	})
	driver, err := rexdriver.OpenLaunch(t.Context(), run.Staffing())
	if err != nil {
		t.Fatal(err)
	}
	endpoint, err := rexclient.Endpoint(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	feed, err := driver.TurnFeed(ctx, endpoint)
	if err != nil {
		t.Fatal(err)
	}
	defer feed.Close()
	snapshot, _, err := feed.CurrentWithProcesses(ctx)
	if err != nil {
		t.Fatal(err)
	}
	observed := observeTurnProcesses(snapshot)
	if observed.Run.Generation() != f.w.generation || observed.Instance != "turn-processes" || len(observed.Recovery) != 2 {
		t.Fatalf("observation = %+v", observed)
	}
	if len(snapshot.Processes) != 2 || snapshot.Processes[0].Status != rexclient.StatusAbsent ||
		snapshot.Processes[1].Status != rexclient.StatusDone {
		t.Fatalf("Rex program status observations = %+v", snapshot.Processes)
	}
	missing, live := observed.Recovery[0], observed.Recovery[1]
	if missing.Agent.Member.Name != "demo-builder" || missing.Presence != recovery.Unavailable || missing.Report != recovery.NoReport {
		t.Fatalf("unobserved invocation = %+v", missing)
	}
	if live.Agent.Member.Name != "demo-lead" || string(live.Agent.Pane) != lead.BlockID ||
		live.Presence != recovery.Live || live.Report != recovery.ReadyReport {
		t.Fatalf("observed invocation = %+v", live)
	}
}
