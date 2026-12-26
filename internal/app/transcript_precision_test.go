package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/agentcli/transcript"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/staffing/statefile/sessionlog"
)

func TestTranscriptDoesNotAttributeTheSameAgySecondToTwoOwners(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	const id = "11111111-2222-3333-4444-555555555555"
	log := filepath.Join(home, ".gemini", "antigravity-cli", "brain", id, ".system_generated", "logs", "transcript_full.jsonl")
	if err := os.MkdirAll(filepath.Dir(log), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(log, []byte(`{"type":"PLANNER_RESPONSE","created_at":"2026-12-23T04:13:26Z","content":"reply"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 23, 4, 13, 26, 0, time.UTC)
	ref := staffing.ConversationKey{Agent: "agy", Kind: "id", Value: id}
	candidate := func(team string, start, end time.Duration) transcriptCandidate {
		t.Helper()
		window, err := transcript.NewWindow(at.Add(start), at.Add(end))
		if err != nil {
			t.Fatal(err)
		}
		return transcriptCandidate{window: window, use: staffing.ConversationUse{
			Key: ref, Owner: staffing.ConversationOwnerInference{Instance: team, Agent: "lead"},
			Start: at.Add(start), End: at.Add(end), Complete: true,
		}}
	}
	first := candidate("one", 100*time.Millisecond, 200*time.Millisecond)
	second := candidate("two", 300*time.Millisecond, 400*time.Millisecond)
	var result TranscriptResult
	result.read(t.Context(), []transcriptCandidate{second}, sessionlog.ConversationCompetition{Uses: []staffing.ConversationUse{first.use}})
	if len(result.Rows) != 0 || len(result.Sessions) != 1 || result.Sessions[0].Reason != "overlap" {
		t.Fatalf("ambiguous transcript attribution: %+v", result)
	}
}
