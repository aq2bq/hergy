package statefile

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/turntaking"
)

func TestParticipationKeepsCheckpointRosterKey(t *testing.T) {
	at := time.Unix(123, 0).UTC()
	ref := staffing.MemberRef{
		Launch: "launch", Name: "worker",
		Hire: staffing.HireRef{Name: "worker", At: at},
	}
	teamInstance := turntaking.NewInstance(ref.Launch)
	teamInstance.SetParticipations([]staffing.Participation{{
		Label: ref.Name, Member: ref,
		Agent: staffing.AgentRef{Member: ref, ID: "invocation", Pane: "pane"},
	}}, at)

	path := filepath.Join(t.TempDir(), "turns.json")
	if err := Write(path, "team", teamInstance); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var wire struct {
		Model map[string]json.RawMessage `json:"turntaking"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatal(err)
	}
	var roster []int
	if err := json.Unmarshal(wire.Model["Roster"], &roster); err != nil || len(roster) != 1 || roster[0] != 1 {
		t.Fatalf("checkpoint Roster = %s, %v; want [1]", wire.Model["Roster"], err)
	}
	loaded, _, err := ReadInstance(path)
	if err != nil {
		t.Fatal(err)
	}
	if member := loaded.NamedMember(ref.Name); member == nil || member.Ref() != ref {
		t.Fatalf("restored participation = %+v; want %+v", member, ref)
	}
}
