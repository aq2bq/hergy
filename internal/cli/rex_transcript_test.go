package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/app"
	"github.com/aq2bq/hergy/internal/domain/name"
)

func TestRexTranscriptConfirmsTheExactLiveBlockAfterFailedClose(t *testing.T) {
	f, root := newCLIRex(t)
	nativeTranscriptFixtures(t, f)
	old, current := cliBlock(1, "demo-lead", "idle"), cliBlock(2, "demo-lead", "idle")
	window := cliWindow(1, "demo", current)
	registerCLIRun(t, f.proj, "demo", "demo", window)
	placeCLIWindows(t, root, window)
	generation := cliTranscriptGeneration(t, f, "demo")
	record := func(block, phase string) string {
		return transcriptRecord(t, "demo", generation, "lead", "claude", claudeFixtureID, block, phase, false)
	}
	write := func(block string) {
		writeTranscriptLog(t, f, "demo", strings.Join([]string{
			record(block, "started"), record(block, "closing"), record(block, "close_failed"),
		}, "\n"))
	}

	write(old.ID)
	out, _, code := run("transcript", "demo", "--json")
	result := parseTranscriptResult(t, out)
	if code != 2 || len(result.Rows) != 0 || len(result.Sessions) != 1 || result.Sessions[0].Reason != "unknown_end" {
		t.Fatalf("a different block supplied the end: exit %d, %+v", code, result)
	}

	write(current.ID)
	team, err := name.ParseInstanceName("demo")
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 1, 1, 0, 0, 3, 456_000_000, time.UTC)
	live, err := app.ReadTranscript(t.Context(), app.TranscriptInput{Instance: team, Now: func() time.Time { return at }})
	if err != nil || live.Incomplete() || len(live.Rows) != 2 || live.Sessions[0].After != 1 {
		t.Fatalf("live block did not supply the injected end: %+v, %v", live, err)
	}
}

func TestRexTranscriptWithholdsDamagedTailWhileTheOtherRunIsLive(t *testing.T) {
	f, root := newCLIRex(t)
	nativeTranscriptFixtures(t, f)
	writeTranscriptLog(t, f, "demo", strings.Join([]string{
		transcriptRecord(t, "demo", "ours", "lead", "claude", claudeFixtureID, "%1", "started", false),
		transcriptRecord(t, "demo", "ours", "lead", "claude", claudeFixtureID, "%1", "closing", false),
	}, "\n"))
	block := cliBlock(2, "other-builder", "idle")
	window := cliWindow(2, "other", block)
	registerCLIRun(t, f.proj, "other", "other", window)
	placeCLIWindows(t, root, window)
	generation := cliTranscriptGeneration(t, f, "other")
	older := strings.NewReplacer("2026-01-01", "2025-12-31")
	writeTranscriptLog(t, f, "other", strings.Join([]string{
		older.Replace(transcriptRecord(t, "other", generation, "builder", "codex", codexFixtureID, block.ID, "started", false)),
		older.Replace(transcriptRecord(t, "other", generation, "builder", "codex", codexFixtureID, block.ID, "closing", false)),
		"corrupt",
	}, "\n"))
	team, err := name.ParseInstanceName("demo")
	if err != nil {
		t.Fatal(err)
	}
	input := app.TranscriptInput{Instance: team, Now: func() time.Time {
		return time.Date(2026, 1, 1, 1, 0, 0, 0, time.UTC)
	}}
	live, err := app.ReadTranscript(t.Context(), input)
	if err != nil || len(live.Rows) != 0 || len(live.Sessions) != 1 || live.Sessions[0].Reason != "overlap_unchecked" {
		t.Fatalf("live run with a damaged tail: %+v, %v", live, err)
	}

	if err := os.Remove(filepath.Join(root, window.ID)); err != nil {
		t.Fatal(err)
	}
	ended, err := app.ReadTranscript(t.Context(), input)
	if err != nil || ended.Incomplete() || len(ended.Rows) != 2 {
		t.Fatalf("ended older run with a damaged tail: %+v, %v", ended, err)
	}
}

func cliTranscriptGeneration(t *testing.T, f *fixture, team string) string {
	t.Helper()
	var state struct {
		Generation string `json:"Generation"`
	}
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(f.state, "hergy", "teams", team+".json"))), &state); err != nil {
		t.Fatal(err)
	}
	return state.Generation
}
