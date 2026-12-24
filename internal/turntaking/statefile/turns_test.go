package statefile

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/turntaking"
)

func TestRestoreReadsOnlyTheModelField(t *testing.T) {
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	team := turntaking.NewTeam("one")
	dev := staffing.MemberRef{Launch: "one", Name: "dev"}
	lead := staffing.MemberRef{Launch: "one", Name: "lead"}
	devAgent := staffing.AgentRef{Member: dev, ID: "dev-1", Pane: "dev-pane"}
	team.SetRoster([]turntaking.Participation{
		{Label: "dev", Member: dev, Agent: devAgent},
		{Label: "lead", Member: lead, Agent: staffing.AgentRef{Member: lead}},
	}, at)
	tell := team.RecordLegacyTell("lead", "dev", "body", at, false)
	if tell == nil {
		t.Fatal("fixture did not create handoff")
	}
	team.WorkingStarted(team.Member(dev).Agent(), at.Add(time.Second), false)
	path := filepath.Join(t.TempDir(), "turns.json")
	if err := Write(path, "demo", team); err != nil {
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
	wire["team"], wire["holder"], wire["opened"] = json.RawMessage(`"different"`), json.RawMessage(`"human"`), json.RawMessage(`{}`)
	raw, err = json.Marshal(wire)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	loaded, view, err := Read(path)
	if err != nil {
		t.Fatal(err)
	}
	if want := team.LegacyProjection("demo"); !reflect.DeepEqual(view, want) {
		t.Fatalf("projection after reload = %+v; want %+v", view, want)
	}
	display, err := ReadDisplay(path)
	if err != nil {
		t.Fatal(err)
	}
	if display == nil || display.Holder != "dev" || display.From != "lead" ||
		!display.Since.Equal(at) || !reflect.DeepEqual(display.Waits, []string{"lead → dev"}) {
		t.Fatalf("model display after reload = %+v", display)
	}
	h := loaded.Handoffs()[0]
	if h.Turn() == nil || h.Turn() != loaded.Member(dev).Agent().CurrentTurn() ||
		h.Message().Handoff() != h || h.Message().Text() != "body" {
		t.Fatal("checkpoint lost the message or its turn identity")
	}
	wire["turntaking"] = json.RawMessage("null")
	raw, err = json.Marshal(wire)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err = Read(path); err == nil {
		t.Fatal("a corrupt model field must not fall back to the old keys")
	}
}
