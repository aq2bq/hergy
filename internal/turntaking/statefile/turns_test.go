package statefile

import (
	"bytes"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/recovery"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/turntaking"
)

func TestRestoreReadsOnlyTheModelField(t *testing.T) {
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	teamInstance := turntaking.NewInstance("one")
	dev := staffing.MemberRef{Launch: "one", Name: "dev"}
	lead := staffing.MemberRef{Launch: "one", Name: "lead"}
	devAgent := staffing.AgentRef{Member: dev, ID: "dev-1", Pane: "dev-pane"}
	teamInstance.SetParticipations([]staffing.Participation{
		{Label: "dev", Member: dev, Agent: devAgent},
		{Label: "lead", Member: lead, Agent: staffing.AgentRef{Member: lead}},
	}, at)
	tell := teamInstance.RecordLegacyTell("lead", "dev", "body", at, recovery.RecipientDisposition{})
	if tell == nil {
		t.Fatal("fixture did not create handoff")
	}
	teamInstance.ReadPanes(turntaking.PaneReadings{
		Before: []turntaking.PaneReading{{Agent: devAgent, Readiness: turntaking.Idle}},
		Now:    []turntaking.PaneReading{{Agent: devAgent, Readiness: turntaking.Working}}, At: at.Add(time.Second),
	})
	path := filepath.Join(t.TempDir(), "turns.json")
	if err := Write(path, "demo", teamInstance); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var wire map[string]json.RawMessage
	if err = json.Unmarshal(raw, &wire); err != nil {
		t.Fatal(err)
	}
	var checkpoint bytes.Buffer
	if err := json.Indent(&checkpoint, wire["turntaking"], "", "  "); err != nil {
		t.Fatal(err)
	}
	golden, err := os.ReadFile("testdata/checkpoint.json")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(checkpoint.Bytes(), bytes.TrimSpace(golden)) {
		t.Fatalf("checkpoint wire = %s, want %s", checkpoint.Bytes(), golden)
	}
	want := maps.Clone(wire)
	delete(want, "turntaking")
	wire["team"], wire["holder"], wire["opened"] = json.RawMessage(`"different"`), json.RawMessage(`"human"`), json.RawMessage(`{}`)
	raw, err = json.Marshal(wire)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	loaded, legacy, err := ReadInstance(path)
	if err != nil || loaded == nil || legacy != nil {
		t.Fatalf("model-only reload: team=%v legacy=%v err=%v", loaded, legacy, err)
	}
	restored := filepath.Join(filepath.Dir(path), "restored.json")
	if err := Write(restored, "demo", loaded); err != nil {
		t.Fatal(err)
	}
	written, err := os.ReadFile(restored)
	if err != nil {
		t.Fatal(err)
	}
	var projected map[string]json.RawMessage
	if err := json.Unmarshal(written, &projected); err != nil {
		t.Fatal(err)
	}
	delete(projected, "turntaking")
	if !reflect.DeepEqual(projected, want) {
		t.Fatalf("legacy keys after model reload = %s; want %v", written, want)
	}
	display, err := ReadDisplay(path)
	if err != nil {
		t.Fatal(err)
	}
	if display == nil || display.Holder != "dev" || display.From != "lead" ||
		!display.Since.Equal(at) || !reflect.DeepEqual(display.Waits, []string{"lead → dev"}) {
		t.Fatalf("model display after reload = %+v", display)
	}
	record := loaded.Record()
	h := record.Handoffs[0]
	var current *turntaking.TurnRecord
	for _, member := range record.Participations {
		if member.Ref == dev {
			current = member.Agent.Current
		}
	}
	if h.Turn == nil || h.Turn != current || len(current.Handoffs) != 1 ||
		current.Handoffs[0] != h || h.Message == nil || h.Message.Text != "body" {
		t.Fatal("checkpoint lost the message or its turn identity")
	}
	wire["turntaking"] = json.RawMessage("null")
	raw, err = json.Marshal(wire)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		raw  []byte
	}{
		{"invalid model beside usable legacy keys", raw},
		{"malformed document", []byte(`{"team":"demo",`)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(path, tc.raw, 0o600); err != nil {
				t.Fatal(err)
			}
			if loaded, legacy, err := ReadInstance(path); err == nil || loaded != nil || legacy != nil {
				t.Fatalf("ReadTeam returned %v, %v, %v for a corrupt file", loaded, legacy, err)
			}
			if display, err := ReadDisplay(path); err == nil || display != nil {
				t.Fatalf("ReadDisplay returned %v, %v for a corrupt file", display, err)
			}
		})
	}
}

func TestCheckpointKeepsCompletionAndHookJSON(t *testing.T) {
	at := time.Unix(123, 0).UTC()
	hire := staffing.HireRef{Name: "worker", At: at}
	memberRef := staffing.MemberRef{Launch: "launch", Name: "worker", Hire: hire}
	agentRef := staffing.AgentRef{Member: memberRef, ID: "invocation", Pane: "pane"}
	stop := &turntaking.ObservedStop{Kind: turntaking.ReportedDone, Seq: 23, ReportedAt: at, SeenAt: at}
	sequence := 23
	member := &turntaking.MemberRecord{Ref: memberRef, Name: memberRef.Name}
	agent := &turntaking.AgentRecord{Member: member, Ref: agentRef, CompletedReport: stop}
	member.Agent = agent
	agent.Last = &turntaking.TurnRecord{
		Agent: agent, End: &turntaking.TurnEnd{
			Route: turntaking.LateStopInference, At: at, Source: "fixture", Stop: stop, ObservedSequence: &sequence,
		},
	}
	signal := staffing.TurnDoneSignal{
		Launch: memberRef.Launch, Label: memberRef.Name, ID: agentRef.ID, Pane: agentRef.Pane,
		At: at, Source: "fixture", Text: "finished",
	}
	checkpoint := captureCheckpoint(turntaking.InstanceRecord{
		Launch: memberRef.Launch, Participations: []*turntaking.MemberRecord{member},
		Hooks: []turntaking.HookRecord{{Agent: agentRef, Signal: signal}},
	})
	raw, err := json.Marshal(checkpoint)
	if err != nil {
		t.Fatal(err)
	}
	var wire struct {
		Turns []struct {
			End json.RawMessage `json:"End"`
		} `json:"Turns"`
		Hooks []struct {
			Key json.RawMessage `json:"Key"`
		} `json:"Hooks"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatal(err)
	}
	if len(wire.Turns) != 1 || len(wire.Hooks) != 1 {
		t.Fatalf("checkpoint needs one turn and one hook: %s", raw)
	}
	const wantEnd = `{"Route":1,"At":"1970-01-01T00:02:03Z","Source":"fixture","Stop":` +
		`{"Kind":1,"Seq":23,"ReportedAt":"1970-01-01T00:02:03Z","SeenAt":"1970-01-01T00:02:03Z"},"ObservedSequence":23}`
	const wantHook = `{"Agent":{"Member":{"Launch":"launch","Name":"worker","Hire":{"Name":"worker","At":"1970-01-01T00:02:03Z"}},` +
		`"ID":"invocation","Pane":"pane"},"Fact":{"Launch":"launch","Label":"worker","ID":"invocation","Pane":"pane",` +
		`"At":"1970-01-01T00:02:03Z","Text":"finished","Source":"fixture","Conversation":{}}}`
	if got := string(wire.Turns[0].End); got != wantEnd {
		t.Errorf("checkpoint end = %s, want %s", got, wantEnd)
	}
	if got := string(wire.Hooks[0].Key); got != wantHook {
		t.Errorf("checkpoint hook key = %s, want %s", got, wantHook)
	}
}

func TestUnknownTurnResolutionSurvivesCheckpointSave(t *testing.T) {
	at := time.Unix(123, 0).UTC()
	const unknown turntaking.TurnResultKind = 241
	display := roundTripTurnResolution(t, at, unknown)
	if display.Holder != "dev" || !display.Since.Equal(at) {
		t.Fatalf("unknown resolution changed the preceding display: %+v", display)
	}
}

func TestAskedWithoutHandoffSurvivesCheckpointSave(t *testing.T) {
	at := time.Unix(123, 0).UTC()
	display := roundTripTurnResolution(t, at, turntaking.TurnAsked)
	if display.Holder != "dev" || display.From != turntaking.FromOutside(turntaking.OutsideUnidentified).Label() ||
		!display.Since.Equal(at.Add(time.Second)) {
		t.Fatalf("display = %+v, want dev with an unidentified opener", display)
	}
}

func roundTripTurnResolution(t *testing.T, at time.Time, resolution turntaking.TurnResultKind) turntaking.DisplayReading {
	t.Helper()
	member := &turntaking.MemberRecord{Name: "dev", Ref: staffing.MemberRef{Launch: "fixture", Name: "dev"}}
	agent := &turntaking.AgentRecord{Member: member, Ref: staffing.AgentRef{Member: member.Ref, ID: "dev-1", Pane: "dev-pane"}}
	member.Agent = agent
	turn := &turntaking.TurnRecord{Agent: agent, Start: turntaking.OutsideStartInference, StartedAt: at}
	record := turntaking.InstanceRecord{Launch: member.Ref.Launch, Participations: []*turntaking.MemberRecord{member}, Log: []turntaking.TurnLogRecord{
		{Kind: turntaking.OutsideTurnStarted, At: at, Turn: turn},
		{Kind: turntaking.TurnResolved, At: at.Add(time.Second), Turn: turn, Resolution: resolution},
	}}
	var wire struct {
		Model savedInstance `json:"turntaking"`
	}
	wire.Model = savedInstance{Checkpoint: captureCheckpoint(record), Instance: "fixture"}
	path := filepath.Join(t.TempDir(), "turns.json")
	if err := writeTurns(path, wire); err != nil {
		t.Fatal(err)
	}

	instance, legacy, err := ReadInstance(path)
	if err != nil || instance == nil || legacy != nil {
		t.Fatalf("read checkpoint resolution = %v, %+v, %v", instance, legacy, err)
	}
	display := instance.DisplayReading()
	if err := Write(path, "fixture", instance); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	wire.Model = savedInstance{}
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatal(err)
	}
	if log := wire.Model.Log; len(log) != 2 || log[1].Kind != turntaking.TurnResolved || log[1].Resolution != resolution || log[1].Handoff != 0 {
		t.Fatalf("saved log = %+v, want resolution %d with no handoff in the second entry", log, resolution)
	}
	return display
}

func TestForeignSenderKeepsItsNameOnlyInModelDisplay(t *testing.T) {
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	team := turntaking.NewInstance("studio")
	dev := staffing.MemberRef{Launch: "studio", Name: "dev"}
	team.SetParticipations([]staffing.Participation{{Label: "dev", Member: dev}}, at)
	foreign := staffing.Restore(staffing.Registration{Ref: "audit", Invocations: map[string]staffing.Invocation{
		"writer": {Label: "writer", ID: "writer-1", Pane: "writer-pane"},
	}})
	origin, ok := foreign.ResolveTellOrigin("writer-pane", []staffing.PaneObservation{{Label: "writer", Pane: "writer-pane"}})
	if !ok || team.RecordTell(origin, team.NamedMember("dev").Party(), "report", at, recovery.RecipientDisposition{}) == nil {
		t.Fatal("fixture did not create the foreign handoff")
	}
	path := filepath.Join(t.TempDir(), "turns.json")
	if err := Write(path, "studio", team); err != nil {
		t.Fatal(err)
	}
	display, err := ReadDisplay(path)
	if err != nil || display == nil || display.Holder != "dev" || display.From != "writer" {
		t.Fatalf("model display = %+v, err = %v", display, err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var legacy LegacyState
	if err := json.Unmarshal(raw, &legacy); err != nil {
		t.Fatal(err)
	}
	openings := legacy.Opened["dev"]
	if legacy.Holder != "dev" || legacy.From != "human" || len(openings) != 1 || openings[0].By != "human" {
		t.Fatalf("legacy display = %q from %q, openings = %+v", legacy.Holder, legacy.From, openings)
	}
}
