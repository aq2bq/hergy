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

func TestTeamPassCheckpointKeepsHolderThroughRollback(t *testing.T) {
	started := time.Unix(100, 0).UTC()
	passed := started.Add(time.Second)
	member := &turntaking.MemberRecord{Name: "codex", Ref: staffing.MemberRef{Launch: "studio", Name: "codex"}}
	agent := &turntaking.AgentRecord{Member: member, Ref: staffing.AgentRef{Member: member.Ref, ID: "start", Pane: "pane"}}
	member.Agent = agent
	var address staffing.TeamAddress
	if err := address.UnmarshalText([]byte("@audit/codex")); err != nil {
		t.Fatal(err)
	}
	turn := &turntaking.TurnRecord{Agent: agent, Start: turntaking.OutsideStartInference, StartedAt: started,
		End: &turntaking.TurnEnd{At: passed},
		Tell: &turntaking.TellRecord{From: turntaking.PartyRecord{Member: member}, At: passed,
			To: turntaking.PartyRecord{Address: address, Outside: turntaking.OutsideAgent, OutsideMember: staffing.MemberRef{Launch: "audit", Name: "audit-codex"}}}}
	agent.Last = turn
	instance, err := turntaking.Restore(turntaking.InstanceRecord{Launch: member.Ref.Launch, Participations: []*turntaking.MemberRecord{member},
		Log: []turntaking.TurnLogRecord{
			{Kind: turntaking.OutsideTurnStarted, At: started, Turn: turn},
			{Kind: turntaking.TurnResolved, At: passed, Turn: turn, Resolution: turntaking.TurnPassed},
		}})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "studio.json")
	if err := Write(path, "studio", instance); err != nil {
		t.Fatal(err)
	}
	checkDisplay := func(t *testing.T, holder string) {
		t.Helper()
		display, err := ReadDisplay(path)
		if err != nil || display == nil || display.Holder != holder || display.From != "codex" ||
			display.Why != "" || !display.Since.Equal(passed) {
			t.Fatalf("display = %+v, err = %v; want %s from codex at %v", display, err, holder, passed)
		}
	}
	checkDisplay(t, "@audit/codex")

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var wire struct {
		LegacyState
		Model savedInstance `json:"turntaking"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatal(err)
	}
	if wire.Holder != "human" || wire.From != "codex" || wire.Why != "" || !wire.Since.Equal(passed) {
		t.Fatalf("legacy display = %+v", wire.LegacyState)
	}
	log := &wire.Model.Log[1]
	// v0.18.2 reads only Resolution. It skips 1 (Passed) but shows the
	// closing member and timestamp for 0 (Rested).
	if log.Resolution != 0 || log.TeamResolution == nil || *log.TeamResolution != 1 {
		t.Fatalf("saved team pass = %+v", log)
	}

	t.Run("local pass keeps the original wire code", func(t *testing.T) {
		record := instance.Record()
		recipient := &turntaking.MemberRecord{Name: "lead", Ref: staffing.MemberRef{Launch: "studio", Name: "lead"}}
		record.Participations = append(record.Participations, recipient)
		record.Log[1].Turn.Tell.To = turntaking.PartyRecord{Member: recipient}
		log := captureCheckpoint(record).Log[1]
		if log.Resolution != turntaking.TurnPassed || log.TeamResolution != nil {
			t.Fatalf("saved local pass = %+v", log)
		}
	})

	t.Run("checkpoint from before this fix", func(t *testing.T) {
		log.Resolution, log.TeamResolution = turntaking.TurnPassed, nil
		if err := writeTurns(path, wire); err != nil {
			t.Fatal(err)
		}
		checkDisplay(t, "@audit/codex")
	})

	t.Run("checkpoint rewritten by v0.18.2", func(t *testing.T) {
		log.Resolution, log.TeamResolution = turntaking.TurnRested, nil
		wire.Model.Tells[0].To.Address = staffing.TeamAddress{}
		if err := writeTurns(path, wire); err != nil {
			t.Fatal(err)
		}
		checkDisplay(t, "human")
	})
}
