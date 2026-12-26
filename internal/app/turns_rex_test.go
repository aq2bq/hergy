package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/recovery"
	recoveryfile "github.com/aq2bq/hergy/internal/recovery/statefile"
	"github.com/aq2bq/hergy/internal/rexclient"
	"github.com/aq2bq/hergy/internal/rexclient/rexfixture"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter/rexdriver"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
	"github.com/aq2bq/hergy/internal/statefile"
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

func TestRexTurnFilesWakeForRelationsAndPeerDown(t *testing.T) {
	for _, change := range []string{"relation replaced", "peer removed"} {
		t.Run(change, func(t *testing.T) {
			root := t.TempDir()
			peer := filepath.Join(root, "teams", "audit.json")
			writeFile(t, peer, "{}")
			files, err := turnfile.WatchChanges(filepath.Join(root, "teams", "studio.json"))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = files.Close() }()
			relation := filepath.Join(root, "relations.json")
			if err := files.WatchRelations(relation); err != nil {
				t.Fatal(err)
			}
			if change == "relation replaced" {
				temp := filepath.Join(root, ".relations")
				writeFile(t, temp, "[]")
				if err := os.Rename(temp, relation); err != nil {
					t.Fatal(err)
				}
			} else if err := os.Remove(peer); err != nil {
				t.Fatal(err)
			}
			waitTurnFile(t, files)
		})
	}
}

func TestTurnProcessesUseTheSubscribedRexSnapshot(t *testing.T) {
	f := newTurnsFixture(t)
	f.registerKind(t, "codex", false)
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
	statusByMember := make(map[string]rexclient.Status, len(snapshot.Processes))
	for _, process := range snapshot.Processes {
		statusByMember[process.Agent.Member.Name] = process.Status
	}
	builderStatus, hasBuilder := statusByMember["demo-builder"]
	if len(snapshot.Processes) != 2 || !hasBuilder || builderStatus != rexclient.StatusAbsent ||
		statusByMember["demo-lead"] != rexclient.StatusDone {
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

func TestRecoveryForgetsRowsWhenNoMembersAreRegistered(t *testing.T) {
	r, member, initial, now := recoveryFixture(t)
	run := initial.Run
	name := member.ref.Member.Name
	r.watch.Record.Members[name] = recovery.Phase{Agent: member.ref,
		State: recovery.RestartingPhase{Since: now, Previous: member.ref.ID}, Attempts: recovery.Attempts{Try: 2}}
	if err := r.watch.Save(); err != nil {
		t.Fatal(err)
	}
	before := r.watch.Record.Snapshot()
	savedBefore, err := os.ReadFile(r.watch.Path)
	if err != nil {
		t.Fatal(err)
	}

	session := run.Launch().Workspace.ID
	rexfixture.RexSocket(t, func(request rexfixture.RexRequest) string {
		switch request.Method {
		case "session.attach":
			return fmt.Sprintf(`{"view":{"revision":1,"session_id":%q,"windows":[]}}`, session)
		case "server.status":
			return fmt.Sprintf(`{"instance_id":%q}`, initial.Instance)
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
	feed, err := driver.TurnFeed(t.Context(), endpoint)
	if err != nil {
		t.Fatal(err)
	}
	defer feed.Close()

	path := r.store.Path(run.Name())
	// A failed registration read leaves the outstanding claim in place.
	if err := statefile.Write(path, ".test-registration-*", []byte(`{"staffing":`)); err != nil {
		t.Fatal(err)
	}
	watcher := turnWatcher{recovery: r}
	var syntax *json.SyntaxError
	if err := watcher.runRexFeed(t.Context(), nil, feed); !errors.As(err, &syntax) || !reflect.DeepEqual(r.watch.Record.Snapshot(), before) {
		t.Fatalf("malformed registration changed recovery: err=%v, record=%+v", err, r.watch.Record)
	}
	if raw, err := os.ReadFile(r.watch.Path); err != nil || !bytes.Equal(raw, savedBefore) {
		t.Fatalf("malformed registration changed the saved claim: %s, err=%v", raw, err)
	}

	// An empty roster in the same generation removes the members' recovery rows.
	registration := run.Staffing().Registration()
	registration.Invocations = nil
	raw, err := json.Marshal(staffingfile.FromLaunch(staffing.Restore(registration)))
	if err != nil {
		t.Fatal(err)
	}
	if err := statefile.Write(path, ".test-registration-*", raw); err != nil {
		t.Fatal(err)
	}
	snapshot, _, err := feed.CurrentWithProcesses(t.Context())
	if err != nil || snapshot.Run.Generation() != run.Generation() || len(snapshot.Processes) != 0 {
		t.Fatalf("valid empty registration: snapshot=%+v, err=%v", snapshot, err)
	}
	if _, err := r.step(t.Context(), observeTurnProcesses(snapshot), now, nil); err != nil {
		t.Fatal(err)
	}
	var saved recovery.Record
	if err := recoveryfile.Load(r.watch.Path, &saved); err != nil || !saved.BelongsTo(run.Generation()) ||
		len(saved.Members) != 0 || len(r.watch.Record.Members) != 0 {
		t.Fatalf("recovery kept rows for unregistered members: saved=%+v, current=%+v, err=%v", saved, r.watch.Record, err)
	}
}
