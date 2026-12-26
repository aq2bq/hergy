package statefile

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/recovery"
	"github.com/aq2bq/hergy/internal/staffing"
)

func TestRecoveryRecordPersistsOnlyItsGeneration(t *testing.T) {
	dir := t.TempDir()
	var initial recovery.Record
	if err := Load(Path(dir, "demo"), &initial); err != nil || initial.Instance != "" {
		t.Fatalf("initial record: %+v, %v", initial, err)
	}
	at := time.Unix(1000, 0).UTC()
	record := recovery.Record{Generation: "first", Instance: "old", Members: map[string]recovery.Phase{
		"demo-lead": {State: recovery.RestartingPhase{Since: at, Conversation: "session"}, Attempts: recovery.Attempts{Try: 2}},
	}}
	path := Path(dir, "demo")
	if err := Save(path, record); err != nil {
		t.Fatal(err)
	}
	if err := Load(path, &initial); err != nil {
		t.Fatal(err)
	}
	agent := staffing.AgentRef{Member: staffing.MemberRef{Launch: "first", Name: "demo-lead"}, ID: "invocation"}
	other := agent
	other.Member.Launch = "another"
	if !initial.RecipientDisposition("new", agent, nil).ReplacementPending() ||
		initial.RecipientDisposition("new", other, nil).ReplacementPending() {
		t.Fatalf("pending evaluation of %+v", initial)
	}
	if err := Clear(dir, "demo"); err != nil {
		t.Fatal(err)
	}
	if err := Load(path, &initial); err != nil || initial.Instance != "" {
		t.Fatalf("cleared record: %+v, %v", initial, err)
	}
}

func TestRecoveryLegacyFileKeepsReleaseKeys(t *testing.T) {
	at := time.Date(2026, time.January, 2, 3, 4, 5, 0, time.UTC)
	path := Path(t.TempDir(), "demo")
	record := recovery.Record{
		Generation: "generation", Instance: "server", Since: at,
		Members: map[string]recovery.Phase{
			"demo-lead": {State: recovery.RestartingPhase{Since: at, Previous: "original", Conversation: "conversation"}, Attempts: recovery.Attempts{Try: 2}},
		},
		Restarts: []recovery.Restart{{Member: "demo-lead", Conversation: "conversation", At: at, Try: 2}},
	}
	if err := Save(path, record); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]json.RawMessage
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	var want map[string]json.RawMessage
	const legacy = `{
		"generation": "generation", "instance_id": "server", "since": "2026-01-02T03:04:05Z",
		"members": {"demo-lead": {
			"phase": "restarting", "since": "2026-01-02T03:04:05Z", "try": 2,
			"previous_attempt": "original", "session": "conversation"
		}},
		"restarts": [{"member": "demo-lead", "session": "conversation", "at": "2026-01-02T03:04:05Z", "try": 2}]
	}`
	if err := json.Unmarshal([]byte(legacy), &want); err != nil {
		t.Fatal(err)
	}
	for key, value := range want {
		var actual, expected any
		if err := json.Unmarshal(got[key], &actual); err != nil {
			t.Fatalf("%s: %v", key, err)
		}
		if err := json.Unmarshal(value, &expected); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(actual, expected) {
			t.Errorf("%s = %s, want %s", key, got[key], value)
		}
	}
	var model struct {
		Members  map[string]map[string]json.RawMessage `json:"Members"`
		Restarts []map[string]json.RawMessage          `json:"Restarts"`
	}
	if err := json.Unmarshal(got["recovery_model"], &model); err != nil {
		t.Fatal(err)
	}
	if session := model.Members["demo-lead"]["session"]; string(session) != `"conversation"` {
		t.Errorf("model phase session = %s, want conversation", session)
	}
	if len(model.Restarts) != 1 || string(model.Restarts[0]["session"]) != `"conversation"` {
		t.Errorf("model restarts = %s, want one restart with session conversation", got["recovery_model"])
	}

	for _, input := range [][]byte{[]byte(legacy), raw} {
		loaded, err := Read(input)
		if err != nil {
			t.Fatal(err)
		}
		if got := loaded.Members["demo-lead"].StatusConversation(""); got != "conversation" {
			t.Errorf("restored phase session = %q, want conversation", got)
		}
		if len(loaded.Restarts) != 1 || loaded.Restarts[0].Conversation != "conversation" {
			t.Errorf("restored restarts = %+v, want one restart with session conversation", loaded.Restarts)
		}
	}
}

func TestRecoveryStateReadsEitherModelOrLegacy(t *testing.T) {
	tests := []struct {
		name, json string
		launch     staffing.LaunchRef
		instance   string
		invalid    bool
	}{
		{"legacy", `{"generation":"old","instance_id":"old-instance","members":{"lead":{"phase":"restarting","try":3,"previous_attempt":"prior"}}}`, "old", "old-instance", false},
		{"model only", `{"generation":"old","instance_id":["bad"],"members":5,"recovery_model":{"version":1,"launch":"new","members":{"lead":{"phase":"restarting","try":4}}}}`, "new", "", false},
		{"null", `{"generation":"old","recovery_model":null}`, "", "", true},
		{"invalid shape", `{"generation":"old","recovery_model":[]}`, "", "", true},
		{"unknown version", `{"generation":"old","recovery_model":{"version":9}}`, "", "", true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := Read([]byte(test.json))
			if (err != nil) != test.invalid || got.Generation != test.launch || string(got.Instance) != test.instance {
				t.Fatalf("read %+v, err %v", got, err)
			}
			p := got.Members["lead"]
			if state, ok := p.State.(recovery.RestartingPhase); ok && (p.KnowsReportsMissed || p.Agent != (staffing.AgentRef{}) || state.AwaitingReport != (staffing.AgentRef{})) {
				t.Fatalf("manufactured missing facts: %+v", p)
			}
		})
	}
}

func TestRecoveryStateRestoresKnownReportAndParticipant(t *testing.T) {
	path := Path(t.TempDir(), "demo")
	at := time.Unix(1000, 0).UTC()
	member := staffing.MemberRef{Launch: "generation", Name: "helper", Hire: staffing.HireRef{Name: "helper", At: at}}
	old := staffing.AgentRef{Member: member, ID: "old", Pane: "old-pane"}
	next := staffing.AgentRef{Member: member, ID: "next", Pane: "next-pane"}
	initial := recovery.Record{Generation: member.Launch, Instance: "new", Since: at, Members: map[string]recovery.Phase{
		member.Name: {State: recovery.RestartingPhase{Since: at, Previous: old.ID, AwaitingReport: next}, Agent: old, Attempts: recovery.Attempts{Try: 2, ReportsMissed: 1, KnowsReportsMissed: true}},
	}}
	if err := Save(path, initial); err != nil {
		t.Fatal(err)
	}
	var restored recovery.Record
	if err := Load(path, &restored); err != nil || !reflect.DeepEqual(restored, initial) {
		t.Fatalf("restored %+v, err %v", restored, err)
	}
	for _, unrelated := range []staffing.AgentRef{old, {Member: member, ID: "other", Pane: "other-pane"}} {
		restored.Step(member.Launch, "new", at.Add(time.Second),
			[]recovery.Observation{{Agent: unrelated, Presence: recovery.Live, Report: recovery.ReadyReport}})
		if reflect.TypeOf(restored.Members[member.Name].State) != reflect.TypeFor[recovery.RestartingPhase]() {
			t.Fatal("a different invocation's ready report settled the stored claim")
		}
	}
	restored.Step(member.Launch, "new", at.Add(2*time.Second),
		[]recovery.Observation{{Agent: next, Presence: recovery.Live, Report: recovery.ReadyReport}})
	if got := restored.Members[member.Name]; reflect.TypeOf(got.State) != reflect.TypeFor[recovery.SettledPhase]() || got.State.(recovery.SettledPhase).Outcome != recovery.Recovered {
		t.Fatalf("ready replacement did not settle the stored claim: %+v", got)
	}
}

func TestLegacyRecoveryDoesNotAttachToAHireMadeAfterTheRestart(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	record, err := Read([]byte(`{"generation":"gen","instance_id":"new","since":"2026-01-02T03:04:05Z",
		"members":{"worker":{"phase":"checking","since":"2026-01-02T03:04:05Z","try":3}}}`))
	if err != nil {
		t.Fatal(err)
	}
	ref := staffing.AgentRef{Member: staffing.MemberRef{Launch: "gen", Name: "worker",
		Hire: staffing.HireRef{Name: "worker", At: at.Add(time.Second)}}, ID: "new-hire", Pane: "new-pane"}
	req := record.Step("gen", "new", at.Add(time.Minute), []recovery.Observation{{Agent: ref, Presence: recovery.Shell}})
	if p := record.Members["worker"]; req != nil || reflect.TypeOf(p.State) != reflect.TypeFor[recovery.SettledPhase]() || p.Try != 0 {
		t.Fatalf("the new hire inherited the legacy recovery: request=%+v, phase=%+v", req, p)
	}
}

func TestEmptySavedPhaseStepsLikeAMissingRecoveryRow(t *testing.T) {
	at := time.Unix(1000, 0).UTC()
	ref := staffing.AgentRef{Member: staffing.MemberRef{Launch: "gen", Name: "lead"}, ID: "invocation"}
	observed := []recovery.Observation{{Agent: ref, Presence: recovery.Exited}}
	for _, raw := range []string{
		`{"generation":"gen","instance_id":"server","members":{"lead":{"phase":""}}}`,
		`{"recovery_model":{"version":1,"launch":"gen","server_instance":"server","members":{"lead":{"phase":""}}}}`,
	} {
		record, err := Read([]byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		if phase := record.Members["lead"]; reflect.TypeOf(phase.State) != reflect.TypeFor[recovery.SettledPhase]() {
			t.Fatalf("empty row decoded as %+v", phase)
		}
		missing := recovery.Record{Generation: "gen", Instance: "server"}
		gotOffer := record.Step("gen", "server", at, observed)
		wantOffer := missing.Step("gen", "server", at, observed)
		if got := record.Members["lead"]; gotOffer != nil || wantOffer != nil || reflect.TypeOf(got.State) != reflect.TypeFor[recovery.SettledPhase]() ||
			!reflect.DeepEqual(got, missing.Members["lead"]) {
			t.Fatalf("empty row = %+v, offer %v; missing row = %+v, offer %v", got, gotOffer, missing.Members["lead"], wantOffer)
		}
	}
}
