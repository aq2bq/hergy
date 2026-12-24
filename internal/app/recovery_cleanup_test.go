package app

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	harness "github.com/aq2bq/hergy/internal/agentcli"
	"github.com/aq2bq/hergy/internal/app/teststate"
	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/recovery"
	recoveryrex "github.com/aq2bq/hergy/internal/recovery/rexadapter"
	recoveryfile "github.com/aq2bq/hergy/internal/recovery/statefile"
	"github.com/aq2bq/hergy/internal/rexclient"
	"github.com/aq2bq/hergy/internal/rexclient/rexid"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter/rexdriver"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
)

func TestReplacementCleanupPreservesRecoveryProgress(t *testing.T) {
	for _, tc := range []struct {
		name       string
		readyFirst bool
	}{
		{"cleanup before ready", false},
		{"ready before cleanup", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const label = "demo-lead"
			const session = "8e6ce030-e02e-404c-bc53-dcea3def54e7"
			const window = "window:01a27827-3a5c-74e5-a45d-90b85942a5e0"
			const pane = "block:01a27827-3a33-7c5c-b1d2-efc82d98023c"

			root := teststate.RexLaunch(t)
			t.Setenv("TMPDIR", t.TempDir())
			project := t.TempDir()
			if err := teststate.Write(teststate.Team{Name: "demo", Definition: "demo", Project: project, WorkspaceID: teststate.LaunchSession}); err != nil {
				t.Fatal(err)
			}
			kind := agentkind.FromProfile("claude")
			if err := teststate.PlaceRex("demo", label, kind, window, pane); err != nil {
				t.Fatal(err)
			}
			writeFile(t, filepath.Join(root, window), "team:demo")
			writeFile(t, filepath.Join(root, pane), label+" "+window+"\n")
			writeFile(t, filepath.Join(root, pane+".process"), `{"last_exit":{"exit_code":0}}`)
			failure := filepath.Join(root, "fail-close")
			writeFile(t, failure, "*\n")

			store, err := staffingfile.Open()
			if err != nil {
				t.Fatal(err)
			}
			state := teamState(t, "demo")
			old, ok := state.RexAttempt(label)
			if !ok {
				t.Fatal("missing original invocation")
			}
			block, err := rexid.ParseBlock(pane)
			if err != nil {
				t.Fatal(err)
			}
			if changed, err := store.ObserveRexTurn(state.Name(), state.Generation().String(), label, old.ID, kind.String(), block, session); err != nil || !changed {
				t.Fatalf("could not register its conversation: %v", err)
			}
			state = teamState(t, "demo")
			launch := state.Staffing()
			agent, ok := launch.Agent(label)
			if !ok {
				t.Fatal("missing original agent")
			}
			driver, err := rexdriver.Open(t.Context(), state)
			if err != nil {
				t.Fatal(err)
			}
			short := fixtureMemberName("lead")
			full, err := launch.Name().Member(short)
			if err != nil {
				t.Fatal(err)
			}
			member := staffing.MemberStart{Name: full, Short: short.Short(), Kind: kind, Cwd: project}
			wireStart(&member, "demo")

			watch := &recoveryfile.Watch{Path: recoveryfile.Path(t.TempDir(), "demo")}
			t.Cleanup(watch.ReleaseRestart)
			rec := turnRecovery{store: store, watch: watch, driver: recoveryrex.NewPaneReader(driver),
				resolved:     &Resolved{Starts: []staffing.MemberStart{member}},
				lookupResume: func(agentkind.Kind) (harness.Resume, bool) { return &recoveryIO{found: true}, true },
			}
			start := time.Unix(1000, 0).UTC()
			watch.Record.Step(launch.Ref(), "old", start, []recovery.Observation{{Agent: agent.Ref, Presence: recovery.Live, Report: recovery.ReadyReport}})
			observation := turnObservation{Run: state, Instance: teststate.LaunchInstance, Recovery: []recovery.Observation{{Agent: agent.Ref, Presence: recovery.Exited}}}
			if _, err := rec.step(t.Context(), observation, start, nil); err != nil {
				t.Fatal(err)
			}
			placedAt := start.Add(recovery.ShellGrace)
			if _, err := rec.step(t.Context(), observation, placedAt, nil); err == nil {
				t.Fatal("replacement must report failed close and rollback")
			}
			state = teamState(t, "demo")
			placed, ok := state.RexAttempt(label)
			next, found := state.Staffing().Agent(label)
			if !ok || !found || next.Ref == agent.Ref || len(state.OwnedRexPanes()) != 2 {
				t.Fatalf("Staffing did not keep both panes with the replacement registered: %+v", state.OwnedRexPanes())
			}
			if p := watch.Record.Members[label]; p.Kind != recovery.Restarting || p.Try != 1 || p.AwaitingReport != next.Ref || len(watch.Record.Restarts) != 1 {
				t.Fatalf("Recovery lost the placed attempt: phase=%+v, restarts=%v", p, watch.Record.Restarts)
			}

			if !tc.readyFirst {
				writeFile(t, filepath.Join(root, placed.BlockID+".status"), `{"records":[]}`)
			}
			endpoint, err := rexclient.Endpoint(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			feed, err := driver.TurnFeed(t.Context(), endpoint)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(feed.Close)
			snapshot, _, err := feed.CurrentWithProcesses(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			observation = observeTurnProcesses(snapshot)
			wantReport := recovery.NoReport
			if tc.readyFirst {
				wantReport = recovery.ReadyReport
			}
			if observation.Instance != teststate.LaunchInstance || len(observation.Recovery) != 1 ||
				observation.Recovery[0].Agent != next.Ref || observation.Recovery[0].Report != wantReport {
				t.Fatalf("wrong subscribed observation for the replacement: %+v", observation)
			}
			at := placedAt.Add(time.Second)
			deadline, err := rec.step(t.Context(), observation, at, nil)
			if err != nil {
				t.Fatal(err)
			}
			wantPhase, wantOutcome, wantDeadline := recovery.Restarting, recovery.Outcome(""), placedAt.Add(recovery.ReportGrace)
			if tc.readyFirst {
				wantPhase, wantOutcome, wantDeadline = recovery.Settled, recovery.Recovered, time.Time{}
			}
			if p := watch.Record.Members[label]; p.Kind != wantPhase || p.Outcome != wantOutcome || !deadline.Equal(wantDeadline) {
				t.Fatalf("before cleanup: phase=%+v, deadline=%v", p, deadline)
			}
			before := watch.Record.Snapshot()
			calls := filepath.Join(root, "calls")
			callsBefore := readFile(t, calls)

			watcher := turnWatcher{team: state.Name(), generation: state.Generation(), recovery: &rec, out: io.Discard}
			watcher.advancePendingCleanups(t.Context(), feed, snapshot)
			if owned := teamState(t, "demo").OwnedRexPanes(); len(owned) != 2 {
				t.Fatalf("failed cleanup lost ownership of the old pane: %+v", owned)
			}
			if watch.ChangedSince(before) {
				t.Fatalf("failed cleanup changed Recovery: %+v", watch.Record.Members[label])
			}
			if err := os.Remove(failure); err != nil {
				t.Fatal(err)
			}
			snapshot, _, err = feed.CurrentWithProcesses(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			watcher.advancePendingCleanups(t.Context(), feed, snapshot)
			if got := readFile(t, calls); got != callsBefore+"close "+pane+"\nclose "+pane+"\n" {
				t.Fatalf("cleanup did not limit its two effects to closing the old pane: %q", got)
			}
			state = teamState(t, "demo")
			if owned := state.OwnedRexPanes(); len(owned) != 1 || owned[0].BlockID != string(next.Ref.Pane) {
				t.Fatalf("after cleanup, expected only the new pane: %+v", owned)
			}
			if _, err := os.Stat(filepath.Join(root, pane)); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("old pane still present after cleanup: %v", err)
			}
			if _, err := os.Stat(filepath.Join(root, placed.BlockID)); err != nil {
				t.Fatalf("cleanup removed the new pane: %v", err)
			}

			observation.Run = state
			gotDeadline, err := rec.step(t.Context(), observation, at.Add(time.Second), nil)
			if err != nil || !gotDeadline.Equal(deadline) || !reflect.DeepEqual(watch.Record.Snapshot(), before) {
				t.Fatalf("cleanup changed Recovery: phase=%+v, deadline=%v, error=%v", watch.Record.Members[label], gotDeadline, err)
			}
			var saved recovery.Record
			if err := recoveryfile.Load(watch.Path, &saved); err != nil || !reflect.DeepEqual(saved, before) {
				t.Fatalf("cleanup changed saved Recovery: %+v, error=%v", saved, err)
			}
			observation.Recovery[0].Report = recovery.ReadyReport
			if _, err := rec.step(t.Context(), observation, at.Add(2*time.Second), nil); err != nil {
				t.Fatal(err)
			}
			if p := watch.Record.Members[label]; p.Kind != recovery.Settled || p.Outcome != recovery.Recovered || p.Agent != next.Ref || len(watch.Record.Restarts) != 1 {
				t.Fatalf("the ready report did not settle the original replacement: phase=%+v, restarts=%v", p, watch.Record.Restarts)
			}
		})
	}
}
