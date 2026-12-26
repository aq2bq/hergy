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
