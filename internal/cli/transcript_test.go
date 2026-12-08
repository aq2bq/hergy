package cli

import (
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	domainname "github.com/aq2bq/hergy/internal/domain/name"

	"github.com/aq2bq/hergy/internal/ops"
)

const (
	claudeFixtureID = "11111111-2222-3333-4444-555555555555"
	codexFixtureID  = "55555555-4444-3333-2222-111111111111"
)

func TestTranscriptReadsOnlyOwnedEventsFromThreeStores(t *testing.T) {
	f := newFixture(t)
	nativeTranscriptFixtures(t, f)
	writeTranscriptLog(t, f, "demo", strings.Join([]string{
		`{"team":"demo","generation":"old","phase":"began","at":"2026-01-01T00:00:00Z"}`,
		`{"team":"demo","generation":"new","phase":"began","at":"2026-01-01T00:00:01.123Z"}`,
		transcriptRecord(t, "demo", "new", "lead", "claude", claudeFixtureID, "%1", "started", false),
		transcriptRecord(t, "demo", "new", "lead", "claude", claudeFixtureID, "%1", "closing", false),
		transcriptRecord(t, "demo", "new", "builder", "codex", codexFixtureID, "%2", "started", false),
		transcriptRecord(t, "demo", "new", "builder", "codex", codexFixtureID, "%2", "closing", false),
		transcriptRecord(t, "demo", "new", "helper", "opencode", "ses_fixture", "%3", "started", true),
		transcriptRecord(t, "demo", "new", "helper", "opencode", "ses_fixture", "%3", "closing", true),
	}, "\n"))

	out := mustRun(t, "transcript", "demo", "--json")
	result := parseTranscriptResult(t, out)
	if result.Run != 2 || result.Team != "demo" || len(result.Sessions) != 3 {
		t.Fatalf("wrong run or sessions: %+v", result)
	}
	got := make([]string, 0, len(result.Rows))
	for _, row := range result.Rows {
		got = append(got, row.Name+":"+string(row.Kind)+":"+row.Body)
		if row.Session < 1 || row.Session > 3 || result.Sessions[row.Session-1].Name != row.Name {
			t.Fatalf("row has wrong association: %+v", row)
		}
	}
	want := []string{"lead:received:question\nsecond line", `builder:tool_call:read {"file":"fixture.txt"}`,
		"helper:sent:answer", "lead:sent:goodbye"}
	if !slices.Equal(got, want) {
		t.Fatalf("events = %q, want %q", got, want)
	}
	if s := result.Sessions[0]; s.Before != 1 || s.After != 1 || result.Incomplete() {
		t.Fatalf("wrong exclusion counts: %+v", result.Sessions)
	}
	if text := mustRun(t, "transcript", "demo"); !strings.Contains(text, `lead	Received	"question\nsecond line"`) {
		t.Fatalf("unexpected text output %q", text)
	}
	old, _, code := run("transcript", "demo", "--run", "1", "--json")
	if got := parseTranscriptResult(t, old); code != 2 || got.Run != 1 || len(got.Rows) != 0 {
		t.Fatalf("old run: exit %d, %+v", code, got)
	}
}

func TestTranscriptReportsOverlapAndUnreadableRowsWithoutLosingOtherSessions(t *testing.T) {
	f := newFixture(t)
	nativeTranscriptFixtures(t, f)
	claude := filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), "projects", "fixture", claudeFixtureID+".jsonl")
	raw, err := os.ReadFile(claude)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, claude, string(raw)+strings.ReplaceAll(
		`{"type":"user","sessionId":"ID","message":{"content":"missing timestamp"}}`, "ID", claudeFixtureID)+"\ncorrupt\n")

	writeTranscriptLog(t, f, "demo", strings.Join([]string{
		transcriptRecord(t, "demo", "ours", "lead", "claude", claudeFixtureID, "%1", "started", false),
		transcriptRecord(t, "demo", "ours", "lead", "claude", claudeFixtureID, "%1", "closing", false),
		transcriptRecord(t, "demo", "ours", "builder", "codex", codexFixtureID, "%2", "started", false),
		transcriptRecord(t, "demo", "ours", "builder", "codex", codexFixtureID, "%2", "closing", false),
		transcriptRecord(t, "demo", "ours", "helper", "opencode", "ses_missing", "%3", "started", true),
		transcriptRecord(t, "demo", "ours", "helper", "opencode", "ses_missing", "%3", "closing", true),
	}, "\n"))
	writeTranscriptLog(t, f, "other", strings.Join([]string{
		transcriptRecord(t, "other", "theirs", "another", "codex", codexFixtureID, "%4", "started", false),
		transcriptRecord(t, "other", "theirs", "another", "codex", codexFixtureID, "%4", "closing", false),
	}, "\n"))

	out, stderr, code := run("transcript", "demo", "--json")
	result := parseTranscriptResult(t, out)
	if code != 2 || stderr != "" || len(result.Sessions) != 3 || len(result.Rows) != 2 {
		t.Fatalf("partial result: exit=%d, stderr=%q, result=%+v", code, stderr, result)
	}
	if got := result.Sessions; got[0].NoTimestamp != 1 || got[0].Malformed != 1 || got[1].Reason != "overlap" || got[2].Reason != "not_found" {
		t.Fatalf("wrong diagnostics: %+v", got)
	}

	writeTranscriptLog(t, f, "other", transcriptRecord(t, "other", "theirs", "another", "codex", codexFixtureID, "%4", "started", false))
	out, _, code = run("transcript", "demo", "--json")
	result = parseTranscriptResult(t, out)
	if code != 2 || len(result.Rows) != 2 || len(result.Sessions) != 3 || result.Sessions[1].Reason != "unknown_end" {
		t.Fatalf("unknown competing end was treated as a known overlap: exit=%d, result=%+v", code, result)
	}
}

func TestTranscriptContinuesPastDamageInAnotherRecordedRun(t *testing.T) {
	f := newFixture(t)
	nativeTranscriptFixtures(t, f)
	writeTranscriptLog(t, f, "demo", strings.Join([]string{
		`{"team":"demo","generation":"old","phase":"began","at":"not a time"}`,
		transcriptRecord(t, "demo", "new", "lead", "claude", claudeFixtureID, "%1", "started", false),
		transcriptRecord(t, "demo", "new", "lead", "claude", claudeFixtureID, "%1", "closing", false),
	}, "\n"))
	latest := parseTranscriptResult(t, mustRun(t, "transcript", "demo", "--json"))
	if latest.Run != 2 || len(latest.Rows) != 2 {
		t.Fatalf("damaged old run prevented reading latest: %+v", latest)
	}
	old, _, code := run("transcript", "demo", "--run", "1", "--json")
	result := parseTranscriptResult(t, old)
	if code != 2 || len(result.Rows) != 0 || len(result.Sessions) != 1 || result.Sessions[0].Reason != "format" {
		t.Fatalf("damaged run: exit %d, %+v", code, result)
	}
}

func TestTranscriptNeedsTheRegisteredLivePaneAfterAFailedClose(t *testing.T) {
	f := newFixture(t)
	nativeTranscriptFixtures(t, f)
	seedRunningTeam(t, f.proj, "demo", "demo")
	raw, err := os.ReadFile(filepath.Join(f.state, "hergy", "teams", "demo.json"))
	if err != nil {
		t.Fatal(err)
	}
	var state struct {
		Generation string `json:"generation"`
	}
	if err := json.Unmarshal(raw, &state); err != nil {
		t.Fatal(err)
	}
	start := transcriptRecord(t, "demo", state.Generation, "lead", "claude", claudeFixtureID, "%1", "started", false)
	closing := transcriptRecord(t, "demo", state.Generation, "lead", "claude", claudeFixtureID, "%1", "closing", false)
	failed := transcriptRecord(t, "demo", state.Generation, "lead", "claude", claudeFixtureID, "%1", "close_failed", false)
	writeTranscriptLog(t, f, "demo", strings.Join([]string{start, closing, failed}, "\n"))
	tabs := `{"tab_id":"t1","label":"demo","workspace_id":"w1"}`
	agent := `{"name":"demo-lead","agent":"claude","pane_id":"PANE","tab_id":"t1"}`
	f.runningHerdr(t, tabs, strings.ReplaceAll(agent, "PANE", "%2"))
	out, _, code := run("transcript", "demo", "--json")
	result := parseTranscriptResult(t, out)
	if code != 2 || len(result.Rows) != 0 || len(result.Sessions) != 1 || result.Sessions[0].Reason != "unknown_end" {
		t.Fatalf("another pane supplied the end: exit %d, %+v", code, result)
	}

	f.runningHerdr(t, tabs, strings.ReplaceAll(agent, "PANE", "%1"))
	team, err := domainname.ParseTeamName("demo")
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 1, 1, 0, 0, 3, 456_000_000, time.UTC)
	live, err := ops.ReadTranscript(t.Context(), ops.TranscriptInput{Team: team, Now: func() time.Time { return at }})
	if err != nil || live.Incomplete() || len(live.Rows) != 2 || live.Sessions[0].After != 1 {
		t.Fatalf("live read did not use its current time: %+v, %v", live, err)
	}
}

func nativeTranscriptFixtures(t *testing.T, f *fixture) {
	t.Helper()
	root := filepath.Dir(f.cfg)
	claude, codex, data := filepath.Join(root, "claude"), filepath.Join(root, "codex"), filepath.Join(root, "data")
	t.Setenv("CLAUDE_CONFIG_DIR", claude)
	t.Setenv("CODEX_HOME", codex)
	t.Setenv("XDG_DATA_HOME", data)
	writeFile(t, filepath.Join(claude, "projects", "fixture", claudeFixtureID+".jsonl"), strings.ReplaceAll(`
{"type":"user","timestamp":"2026-01-01T00:00:01.122Z","sessionId":"ID","message":{"content":"prior work"}}
{"type":"user","timestamp":"2026-01-01T00:00:01.123Z","sessionId":"ID","message":{"content":"question\nsecond line"}}
{"type":"api-request-blob","timestamp":"2026-01-01T00:00:03Z","sessionId":"ID","message":{"content":"goodbye"}}
{"type":"assistant","timestamp":"2026-01-01T00:00:03.456Z","sessionId":"ID","message":{"content":[{"type":"thinking","thinking":"hidden"},{"type":"text","text":"goodbye"}],"usage":{"input_tokens":100}}}
{"type":"assistant","timestamp":"2026-01-01T00:00:03.457Z","sessionId":"ID","message":{"content":"after close observation"}}
`, "ID", claudeFixtureID))
	writeFile(t, filepath.Join(codex, "sessions", "rollout-fixture-"+codexFixtureID+".jsonl"), strings.ReplaceAll(`
{"type":"session_meta","payload":{"id":"ID"}}
{"type":"response_item","timestamp":"2026-01-01T00:00:02Z","payload":{"type":"function_call","name":"read","arguments":"{\"file\":\"fixture.txt\"}"}}
{"type":"response_item","timestamp":"2026-01-01T00:00:02Z","payload":{"type":"reasoning","summary":[{"text":"hidden"}]}}
`, "ID", codexFixtureID))
	dbPath := filepath.Join(data, "opencode", "opencode.db")
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o700); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.ExecContext(t.Context(), `
CREATE TABLE session (id TEXT PRIMARY KEY);
CREATE TABLE message (id TEXT PRIMARY KEY, session_id TEXT, data TEXT);
CREATE TABLE part (id TEXT PRIMARY KEY, session_id TEXT, message_id TEXT, time_created INTEGER, data TEXT);
INSERT INTO session VALUES ('ses_fixture'), ('ses_unrelated');
INSERT INTO message VALUES ('m','ses_fixture','{"role":"assistant"}'), ('m-other','ses_unrelated','{"role":"user"}');
INSERT INTO part VALUES
('p','ses_fixture','m',1767225603000,'{"type":"text","text":"answer"}'),
('p-other','ses_unrelated','m-other',1767225603000,'{"type":"text","text":"unrelated"}');`)
	if err != nil {
		t.Fatal(err)
	}
}

func transcriptRecord(t *testing.T, team, generation, name, agent, id, pane, phase string, worker bool) string {
	t.Helper()
	at := "2026-01-01T00:00:01.600Z"
	if phase == "closing" {
		at = "2026-01-01T00:00:03.456Z"
	}
	body, err := json.Marshal(map[string]any{
		"team": team, "generation": generation, "phase": phase, "at": at, "requested_at": "2026-01-01T00:00:01.123Z",
		"name": name, "herdr": team + "-" + name, "kind": agent, "pane": pane, "worker": worker,
		"reference": map[string]string{"source": "fixture", "agent": agent, "kind": "id", "value": id},
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

func writeTranscriptLog(t *testing.T, f *fixture, team, content string) {
	t.Helper()
	writeFile(t, filepath.Join(f.state, "hergy", "sessions", team+".jsonl"), content+"\n")
}

func parseTranscriptResult(t *testing.T, text string) ops.TranscriptResult {
	t.Helper()
	var result ops.TranscriptResult
	if err := json.Unmarshal([]byte(text), &result); err != nil {
		t.Fatalf("decode transcript: %v, output %q", err, text)
	}
	return result
}
