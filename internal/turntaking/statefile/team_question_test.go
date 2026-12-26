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

func teamQuestionFixture(t *testing.T, queued bool) *turntaking.Instance {
	t.Helper()
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	dev := &turntaking.MemberRecord{Name: "dev", Ref: staffing.MemberRef{Launch: "studio", Name: "dev"}}
	writer := &turntaking.MemberRecord{Name: "writer", Ref: staffing.MemberRef{Launch: "studio", Name: "writer"}}
	dev.Agent = &turntaking.AgentRecord{Member: dev, Readiness: turntaking.Idle,
		Ref: staffing.AgentRef{Member: dev.Ref, ID: "dev-1", Pane: "dev-pane"}}
	stopped := &turntaking.TurnRecord{Agent: dev.Agent, Reply: "original result",
		End: &turntaking.TurnEnd{At: at, Route: turntaking.TurnDone}}
	dev.Agent.Last = stopped
	var from staffing.TeamAddress
	if err := from.UnmarshalText([]byte("@audit/writer")); err != nil {
		t.Fatal(err)
	}
	remote := turntaking.PartyRecord{Address: from, Outside: turntaking.OutsideAgent,
		OutsideMember: staffing.MemberRef{Launch: "audit", Name: "audit-writer"}}
	handoff := &turntaking.HandoffRecord{From: remote, To: turntaking.PartyRecord{Member: dev},
		Turn: stopped, State: turntaking.Asked, LegacyOpenedAt: &at}
	q := &turntaking.QuestionRecord{Turn: stopped, Handoffs: []*turntaking.HandoffRecord{handoff}, AskedAt: at,
		PartyCandidates: []turntaking.PartyRecord{remote, {Member: writer}}}
	if queued {
		dev.WaitingQuestions = []*turntaking.QuestionRecord{q}
	} else {
		dev.Question = q
	}
	instance, err := turntaking.Restore(turntaking.InstanceRecord{Launch: "studio",
		Participations: []*turntaking.MemberRecord{dev, writer}, Handoffs: []*turntaking.HandoffRecord{handoff}})
	if err != nil {
		t.Fatal(err)
	}
	return instance
}

func TestTeamQuestionCheckpointKeepsLegacyCandidatesOnlyWhileQueued(t *testing.T) {
	for _, tc := range []struct {
		name       string
		queued     bool
		candidates int
	}{
		{"asked", false, 0},
		{"queued", true, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			instance := teamQuestionFixture(t, tc.queued)
			path := filepath.Join(t.TempDir(), "studio.json")
			if err := Write(path, "studio", instance); err != nil {
				t.Fatal(err)
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var wire struct {
				Turntaking savedInstance `json:"turntaking"`
			}
			if err := json.Unmarshal(raw, &wire); err != nil {
				t.Fatal(err)
			}
			row := wire.Turntaking.Questions[0]
			if len(row.Candidates) != tc.candidates || len(row.PartyCandidates) != 2 {
				t.Fatalf("question checkpoint = %+v", row)
			}
			restored, _, err := ReadInstance(path)
			if err != nil {
				t.Fatal(err)
			}
			member := restored.Record().Participations[0]
			q := member.Question
			if tc.queued {
				q = member.WaitingQuestions[0]
			}
			if len(q.PartyCandidates) != 2 || q.PartyCandidates[0].Address.String() != "@audit/writer" ||
				q.PartyCandidates[1].Member.Name != "writer" {
				t.Fatalf("restored choices = %+v", q.PartyCandidates)
			}
		})
	}
}
