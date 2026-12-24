package statefile

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/staffing"
)

func TestReadUsesOnlyTheAuthoritativeStaffingField(t *testing.T) {
	for _, raw := range []string{
		`{"backend":false,"generation":["old"],"workers":"invalid","staffing":{"backend":"rex","generation":"new","team":"demo"}}`,
		`{"backend":"other","generation":"old","workers":[{"name":"old-worker"}],"staffing":{"backend":"rex","generation":"new","team":"demo"}}`,
	} {
		l, active, err := Read([]byte(raw))
		if err != nil || !active || l.Ref() != "new" || len(l.Registration().Hires) != 0 {
			t.Fatalf("read projected instead of authoritative fields: %v %v %v", l, active, err)
		}
	}
	if _, _, err := Read([]byte(`{"backend":"rex","generation":"old","staffing":null}`)); err == nil {
		t.Fatal("a present invalid staffing field fell back to the old registration")
	}
}

func TestStaffingFactsRoundTripAcrossAnOldWriter(t *testing.T) {
	l := ImportLegacy(LegacyRegistration{Backend: "rex", Generation: "launch", Team: "demo", Workers: []Worker{{Name: "demo-worker", Time: time.Unix(123, 456)}, {Name: "unknown-worker"}}})
	worker := l.Member("demo-worker")
	newFile, err := json.Marshal(FromLaunch(l))
	if err != nil {
		t.Fatal(err)
	}
	var oldWriter LegacyRegistration
	if err := json.Unmarshal(newFile, &oldWriter); err != nil {
		t.Fatal(err)
	}
	rewritten, err := json.Marshal(oldWriter)
	if err != nil {
		t.Fatal(err)
	}
	restored, active, err := Read(rewritten)
	if err != nil || !active || restored.Member("demo-worker") != worker || worker.Launch != staffing.LaunchRef("launch") || worker.Hire == (staffing.HireRef{}) || restored.Member("unknown-worker").Hire != (staffing.HireRef{}) {
		t.Fatalf("old writer changed the worker reference: %v %v", active, err)
	}
}

func TestBootstrapHistoryKeepsItsInvocationEvenAfterAnotherHire(t *testing.T) {
	hiredAt := time.Unix(123, 456).UTC()
	l := ImportLegacy(LegacyRegistration{
		Backend: "rex", Generation: "launch", Team: "demo",
		Workers:     []Worker{{Name: "demo-worker", Time: hiredAt}},
		RexAttempts: map[string]RexAttempt{"demo-worker": {ID: "first", Label: "demo-worker", BlockID: "pane"}},
	})
	old, exists := l.Agent("demo-worker")
	if !exists {
		t.Fatal("first hire is missing")
	}
	l.RecordStartup(staffing.StartupPartial)
	if _, err := l.RecordPromptResult(staffing.PromptInput{Agent: old.Ref, Operation: staffing.PromptInitial}, staffing.ReceiptRefused, time.Time{}); err != nil {
		t.Fatal(err)
	}
	l.RemoveHire("demo-worker")
	l.Hire(staffing.Hire{Name: "demo-worker", Time: hiredAt.Add(time.Second)})
	wire := FromLaunch(l)
	raw, err := json.Marshal(wire)
	if err != nil {
		t.Fatal(err)
	}
	restored, active, err := Read(raw)
	if err != nil || !active {
		t.Fatalf("read new writer: %v, active=%t", err, active)
	}
	reg := restored.Registration()
	want := staffing.PromptOutcome{Agent: old.Ref, Result: staffing.ReceiptRefused}
	if reg.Startup != staffing.StartupPartial || len(reg.Bootstrap) != 1 || reg.Bootstrap[0] != want {
		t.Fatalf("restored bootstrap = %+v, startup = %q", reg.Bootstrap, reg.Startup)
	}
	legacy, err := json.Marshal(wire.LegacyRegistration)
	if err != nil {
		t.Fatal(err)
	}
	restored, active, err = Read(legacy)
	if err != nil || !active || restored.Member("demo-worker") == old.Ref.Member {
		t.Fatalf("read old writer: %v, active=%t", err, active)
	}
	if reg := restored.Registration(); reg.Startup != "" || len(reg.Bootstrap) != 0 || len(reg.Received) != 0 {
		t.Fatalf("old format fabricated startup or receipt facts: %+v", reg)
	}
}

func TestUpResumeSelectionDoesNotChangeTheLegacySessionSlot(t *testing.T) {
	l := ImportLegacy(LegacyRegistration{Backend: "rex", Generation: "launch", Team: "demo"})
	const selected = "chosen"
	start, err := l.Stage("demo-lead", "attempt", agentkind.FromProfile("codex"), staffing.ConversationSelection{Ref: selected})
	if err != nil {
		t.Fatal(err)
	}
	if err := l.Place(start, "window", "pane", ""); err != nil {
		t.Fatal(err)
	}
	wire := FromLaunch(l)
	if got := wire.RexAttempts["demo-lead"].SessionID; got != "" {
		t.Fatalf("up wrote a new value to the legacy session slot: %q", got)
	}
	raw, err := json.Marshal(wire)
	if err != nil {
		t.Fatal(err)
	}
	restored, active, err := Read(raw)
	if err != nil || !active {
		t.Fatalf("read: %v, active=%t", err, active)
	}
	agent, exists := restored.Agent("demo-lead")
	if !exists || agent.Conversation.Active() != selected || agent.Conversation.Reported != "" {
		t.Fatalf("restored up lacks its selection: %+v", agent)
	}
}

func TestWorkerProfileAtLaunchKeepsItsSavedKeys(t *testing.T) {
	const raw = `{
		"backend":"rex","generation":"launch","team":"demo",
		"worker_definitions":[{"from":"lead","purpose":"review","profile":"initial","start":"args","env":"vars"}],
		"workers":[{"name":"demo-worker","from":"lead","purpose":"review"}]
	}`
	l, active, err := Read([]byte(raw))
	if err != nil || !active {
		t.Fatalf("read: %v, active=%t", err, active)
	}
	wire := FromLaunch(l)
	want := WorkerDefinition{From: "lead", Purpose: "review", Profile: "initial", Start: "args", Env: "vars"}
	if len(wire.WorkerDefinitions) != 1 || wire.WorkerDefinitions[0] != want {
		t.Fatalf("legacy worker definitions = %+v", wire.WorkerDefinitions)
	}
	if len(wire.Staffing.WorkerDefinitions) != 1 || wire.Staffing.WorkerDefinitions[0] != want {
		t.Fatalf("staffing worker definitions = %+v", wire.Staffing.WorkerDefinitions)
	}
	if len(wire.Workers) != 1 || wire.Workers[0].Name != "demo-worker" {
		t.Fatalf("worker participation = %+v", wire.Workers)
	}
}
