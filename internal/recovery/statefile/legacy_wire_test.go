package statefile_test

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/recovery"
	recoveryrex "github.com/aq2bq/hergy/internal/recovery/rexadapter"
	"github.com/aq2bq/hergy/internal/recovery/statefile"
	v017 "github.com/aq2bq/hergy/internal/recovery/statefile/internal/v017"
	"github.com/aq2bq/hergy/internal/rexclient"
	"github.com/aq2bq/hergy/internal/staffing"
)

type observation struct {
	second   int
	instance string
	id       string
	presence string
	status   string
	claim    bool
}

const generation = "generation"

var restartEvents = []observation{
	{0, "first", "old", "live", "idle", false},
	{1, "second", "old", "exited", "", false},
	{31, "second", "old", "exited", "", true},
	{32, "second", "old", "live", "idle", false},
	{91, "second", "new", "exited", "", false},
	{150, "second", "new", "exited", "", false},
	{151, "second", "new", "exited", "", true},
	{152, "second", "next", "live", "idle", false},
}

func TestRecoveryLegacyProjectionAcrossMixedWriters(t *testing.T) {
	// Try every old/new combination through the first claim, its timeout,
	// and the first reading after the timeout.
	short := restartEvents[:6]
	for mask := range 1 << len(short) {
		t.Run(fmt.Sprintf("writers-%02x", mask), func(t *testing.T) {
			writers := make([]bool, len(short))
			for i := range writers {
				writers[i] = mask&(1<<i) != 0
			}
			compareWriters(t, short, writers)
		})
	}
	for _, seed := range []int64{4, 12, 37, 120, 243, 604} {
		t.Run(fmt.Sprintf("seed-%d", seed), func(t *testing.T) {
			random := rand.New(rand.NewSource(seed))
			var events []observation
			var writers []bool
			for generation := range 5 {
				for _, e := range restartEvents {
					e.second += generation * 200
					events = append(events, e)
					writers = append(writers, random.Intn(2) == 1)
				}
			}
			compareWriters(t, events, writers)
		})
	}
}

func compareWriters(t *testing.T, events []observation, useNew []bool) {
	t.Helper()
	dir := t.TempDir()
	control, mixed := filepath.Join(dir, "control.json"), filepath.Join(dir, "mixed.json")
	for i, event := range events {
		oldClaim, err := writeLegacy(control, event)
		if err != nil {
			t.Fatalf("control step %d: %v", i, err)
		}
		var claim bool
		if useNew[i] {
			claim, err = writeModel(mixed, event)
		} else {
			claim, err = writeLegacy(mixed, event)
		}
		if err != nil || claim != oldClaim {
			t.Fatalf("step %d: claim %v vs %v, err %v\nevents=%+v\nnew writers=%v", i, claim, oldClaim, err, events, useNew)
		}
		got, want := readKeys(t, mixed), readKeys(t, control)
		if _, found := got["recovery_model"]; found != useNew[i] {
			t.Fatalf("step %d: recovery_model presence %v with new writer=%v", i, found, useNew[i])
		}
		delete(got, "recovery_model")
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("step %d: legacy keys changed\ngot=%+v\nwant=%+v\nevents=%+v\nnew writers=%v", i, got, want, events, useNew)
		}
	}
}

func writeLegacy(path string, e observation) (bool, error) {
	var r v017.Record
	if err := v017.Load(path, &r); err != nil {
		return false, err
	}
	now := time.Unix(1000+int64(e.second), 0).UTC()
	o := v017.Observation{Member: "lead", Attempt: e.id, Status: e.status, Presence: v017.Presence(presence(e.presence))}
	req := r.Step(generation, e.instance, now, []v017.Observation{o})
	claimed := e.claim && req != nil && r.Begin(*req, now)
	if claimed {
		r.RecordRestart("lead", "conversation")
	}
	return claimed, v017.Save(path, r)
}

func writeModel(path string, e observation) (bool, error) {
	var r recovery.Record
	if err := statefile.Load(path, &r); err != nil {
		return false, err
	}
	now := time.Unix(1000+int64(e.second), 0).UTC()
	ref := staffing.AgentRef{Member: staffing.MemberRef{Launch: generation, Name: "lead"},
		ID: staffing.InvocationID(e.id), Pane: staffing.PaneRef(e.id)}
	o := recovery.Observation{Agent: ref, Report: recoveryrex.ReadinessReport(rexclient.ParseStatus(e.status)), Presence: presence(e.presence)}
	req := r.Step(generation, recovery.ServerInstance(e.instance), now, []recovery.Observation{o})
	claimed := e.claim && req != nil && r.Begin(*req, now)
	if claimed {
		r.RecordRestart("lead", "conversation")
	}
	return claimed, statefile.Save(path, r)
}

func presence(s string) recovery.Presence {
	if s == "exited" {
		return recovery.Exited
	}
	return recovery.Live
}

func readKeys(t *testing.T, file string) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var keys map[string]any
	if err := json.Unmarshal(raw, &keys); err != nil {
		t.Fatal(err)
	}
	return keys
}

func TestRecoveryReloadPreservesClaimAcrossWriterSwitches(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mixed.json")
	for _, event := range restartEvents[:3] {
		if _, err := writeModel(path, event); err != nil {
			t.Fatal(err)
		}
	}
	if claimed, err := writeLegacy(path, restartEvents[3]); err != nil || claimed {
		t.Fatalf("legacy writer repeated the claim: %v, %v", claimed, err)
	}
	var record recovery.Record
	if err := statefile.Load(path, &record); err != nil {
		t.Fatal(err)
	}
	phase := record.Members["lead"]
	if reflect.TypeOf(phase.State) != reflect.TypeFor[recovery.RestartingPhase]() || phase.Try != 1 || phase.State.(recovery.RestartingPhase).Previous != "old" || phase.State.(recovery.RestartingPhase).AwaitingReport.ID != "" {
		t.Fatalf("legacy rewrite lost the claim or made up its result: %+v", phase)
	}
	if claimed, err := writeModel(path, observation{33, "second", "new", "live", "idle", false}); err != nil || claimed {
		t.Fatalf("new writer repeated the claim: %v, %v", claimed, err)
	}
	if err := statefile.Load(path, &record); err != nil {
		t.Fatal(err)
	}
	if got := record.Members["lead"]; reflect.TypeOf(got.State) != reflect.TypeFor[recovery.SettledPhase]() || got.State.(recovery.SettledPhase).Outcome != "" {
		t.Fatalf("the registered ready invocation did not settle the claim without inventing the close result: %+v", got)
	}
}

func TestLegacyRecoveryKeepsTheInvocationOfAFailedClaim(t *testing.T) {
	start := time.Unix(1000, 0).UTC()
	claimedAt := start.Add(recovery.ShellGrace)
	o := []v017.Observation{{Member: "worker", Attempt: "original", Presence: v017.Shell}}
	var old v017.Record
	old.Step(generation, "old", start, o)
	old.Step(generation, "new", start, o)
	offer := old.Step(generation, "new", claimedAt, o)
	if offer == nil || !old.Begin(*offer, claimedAt) {
		t.Fatal("legacy writer did not start a claim")
	}
	old.NeedsHelp(*offer, v017.MissingSession, "recorded", []string{"alternative"})

	path := filepath.Join(t.TempDir(), "recovery.json")
	if err := v017.Save(path, old); err != nil {
		t.Fatal(err)
	}
	want := readKeys(t, path)
	var record recovery.Record
	if err := statefile.Load(path, &record); err != nil {
		t.Fatal(err)
	}
	if err := statefile.Save(path, record); err != nil {
		t.Fatal(err)
	}
	got := readKeys(t, path)
	delete(got, "recovery_model")
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("the failed claim changed after rewrite: got %v, want %v", got, want)
	}

	var restored recovery.Record
	if err := statefile.Load(path, &restored); err != nil {
		t.Fatal(err)
	}
	ref := staffing.AgentRef{Member: staffing.MemberRef{Launch: generation, Name: "worker",
		Hire: staffing.HireRef{Name: "worker", At: start.Add(time.Second)}}, ID: "original", Pane: "pane"}
	restored.Step(generation, "new", claimedAt, []recovery.Observation{{Agent: ref, Presence: recovery.Shell}})
	if phase := restored.Members["worker"]; reflect.TypeOf(phase.State) != reflect.TypeFor[recovery.NeedsPersonPhase]() || phase.Agent != ref || phase.Try != 1 {
		t.Fatalf("the original invocation lost its failed claim: %+v", phase)
	}
}

func TestRecoveryPathsAndRestartLockWorkAcrossVersions(t *testing.T) {
	dir := t.TempDir()
	path := statefile.Path(dir, "demo")
	if old := v017.Path(dir, "demo"); old != path {
		t.Fatalf("old path %q differs from %q", old, path)
	}
	if err := statefile.Save(path, recovery.Record{Generation: "generation", Instance: "old"}); err != nil {
		t.Fatal(err)
	}
	if err := v017.Clear(dir, "demo"); err != nil {
		t.Fatal(err)
	}
	var record recovery.Record
	if err := statefile.Load(path, &record); err != nil || record.Generation != "" {
		t.Fatalf("old down did not clear new recovery: %+v, %v", record, err)
	}
	old, err := v017.TryLock(filepath.Dir(path))
	if err != nil || old == nil {
		t.Fatalf("old lock: %v, %v", old, err)
	}
	if lock, err := statefile.TryLock(filepath.Dir(path)); err != nil || lock != nil {
		_ = old.Close()
		if lock != nil {
			_ = lock.Close()
		}
		t.Fatalf("new watcher entered while the old watcher held the lock: %v, %v", lock, err)
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	next, err := statefile.TryLock(filepath.Dir(path))
	if err != nil || next == nil {
		t.Fatalf("new lock after old release: %v, %v", next, err)
	}
	defer func() { _ = next.Close() }()
	if lock, err := v017.TryLock(filepath.Dir(path)); err != nil || lock != nil {
		if lock != nil {
			_ = lock.Close()
		}
		t.Fatalf("old watcher entered while the new watcher held the lock: %v, %v", lock, err)
	}
}
