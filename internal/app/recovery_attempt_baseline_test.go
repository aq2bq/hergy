package app

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/aq2bq/hergy/internal/display/status"
	"github.com/aq2bq/hergy/internal/recovery"
	recoveryfile "github.com/aq2bq/hergy/internal/recovery/statefile"
	"github.com/aq2bq/hergy/internal/rexclient"
	"github.com/aq2bq/hergy/internal/rexclient/rexid"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter/rexdriver"
	"github.com/aq2bq/hergy/internal/statefile"
	turnfile "github.com/aq2bq/hergy/internal/turntaking/statefile"
)

func TestRecoveryWithoutServerIdentityLeavesReviewUntouched(t *testing.T) {
	r, driver, snapshot, now := recoveryFixture(t)
	before := r.watch.Record.Snapshot()
	snapshot.Instance = ""
	deadline, err := r.step(t.Context(), snapshot, now, nil)
	if err != nil || !deadline.IsZero() || !reflect.DeepEqual(r.watch.Record.Snapshot(), before) ||
		driver.reads != 0 || driver.liveReads != 0 || driver.starts != 0 {
		t.Fatalf("unknown instance: deadline=%v err=%v record=%+v driver=%+v", deadline, err, r.watch.Record, driver)
	}
}

func TestRecoveryDoesNotReviewPastAStaleFirstInvocation(t *testing.T) {
	r, driver, snapshot, now := recoveryFixture(t)
	launch := snapshot.Run.Staffing()
	builder, _ := launch.Agent("demo-builder")
	stale := snapshot.Recovery[0].Agent
	stale.ID = "superseded"
	snapshot.Recovery = []recovery.Observation{
		{Agent: stale, Presence: recovery.Exited},
		{Agent: builder.Ref, Presence: recovery.Exited},
	}
	req := r.watch.Record.Step(launch.Ref(), snapshot.Instance, now, snapshot.Recovery)
	if req == nil || req.Agent() != stale {
		t.Fatalf("expected stale request first, got %v", req)
	}
	if err := r.restart(t.Context(), snapshot, req, now, nil, nil); err != nil {
		t.Fatal(err)
	}
	if driver.reads != 0 || driver.starts != 0 || r.watch.Record.RestartInProgress() {
		t.Fatalf("review continued after a stale request: driver=%+v record=%+v", driver, r.watch.Record)
	}
}

func TestStatusRecoveryPrefersTheRecordedConversation(t *testing.T) {
	r, _, snapshot, now := recoveryFixture(t)
	launch := snapshot.Run.Staffing()
	agent, _ := launch.Agent("demo-lead")
	block, err := rexid.ParseBlock(string(agent.Ref.Pane))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.store.ObserveRexTurn(snapshot.Run.Name(), string(launch.Ref()), agent.Ref.Member.Name, string(agent.Ref.ID), "claude", block, "reported-id"); err != nil {
		t.Fatal(err)
	}
	run, _, err := r.store.Read(snapshot.Run.Name())
	if err != nil {
		t.Fatal(err)
	}
	for conversation, want := range map[staffing.ConversationRef]string{"": "reported-id", "recovery-id": "recovery-id"} {
		record := recovery.Record{Members: map[string]recovery.Phase{
			"demo-lead": {Kind: recovery.Waiting, Conversation: conversation, Since: now},
		}}
		got := withStatusRecovery(status.Row{Name: "demo-lead"}, record, run, nil)
		if got.Recovery == nil || got.Recovery.SessionID != want {
			t.Errorf("conversation %q: got %+v, want %q", conversation, got.Recovery, want)
		}
	}
}

func TestDownOnlyClearsTheLegacyTurnWhenUnregistered(t *testing.T) {
	_, _, snapshot, _ := recoveryFixture(t)
	dir, err := statefile.DefaultDir()
	if err != nil {
		t.Fatal(err)
	}
	for _, team := range []string{"demo", "other", "legacy.team"} {
		turn := turnfile.Path(dir, team)
		record := recoveryfile.Path(dir, team)
		log := turnfile.LogPath(dir, team)
		for _, path := range []string{turn, record, log} {
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte("existing"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if err := finishDownRun(nil, team, staffing.LaunchDown{}); err != nil {
			t.Fatal(err)
		}
		for _, path := range []string{turn, record} {
			if _, err := os.Stat(path); team == "demo" && err != nil || team != "demo" && !errors.Is(err, os.ErrNotExist) {
				t.Errorf("%s after down: %v", path, err)
			}
		}
		if _, err := os.Stat(log); err != nil {
			t.Error(err)
		}
	}
	if snapshot.Run.Generation() == "" {
		t.Fatal("expected registered team to exercise the registration guard")
	}
}

func TestRecoveryFeedDoesNotUseProcessFromAnUnreadableBlock(t *testing.T) {
	_, driver, snapshot, _ := recoveryFixture(t)
	process := rexclient.Process{Foreground: rexclient.ProcessIdentity{PID: 4321, Name: "claude"}}
	got := observeTurnProcesses(rexdriver.RexTurnSnapshot{
		Processes: []rexdriver.RexProcessReading{{Agent: driver.ref, Process: process, ProcessRead: true, Status: rexclient.StatusDone}},
		Run:       snapshot.Run, Instance: string(snapshot.Instance),
	})
	want := recovery.Observation{Agent: driver.ref}
	if len(got.Recovery) != 1 || got.Recovery[0] != want {
		t.Fatalf("unreadable block observation = %+v, want %+v", got.Recovery, want)
	}
}
