package transcript

import (
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const fixtureID = "12345678-1234-1234-1234-123456789abc"

func TestClaudeReadsOnlyOwnedConversationBlocks(t *testing.T) {
	root := t.TempDir()
	put(t, filepath.Join(root, "projects", "project", fixtureID+".jsonl"), strings.ReplaceAll(`
{"type":"user","timestamp":"2026-01-01T00:00:00Z","sessionId":"ID","message":{"content":"question"}}
{"type":"assistant","timestamp":"2026-01-01T00:00:01Z","sessionId":"ID","message":{"usage":{"input_tokens":987},"content":[{"type":"thinking","thinking":"secret"},{"type":"tool_use","name":"Read","input":{"path":"fixture.txt"}}]}}
{"type":"user","timestamp":"2026-01-01T00:00:02Z","sessionId":"ID","message":{"content":[{"type":"tool_result","content":"contents"}]}}
{"type":"assistant","timestamp":"2026-01-01T00:00:03Z","sessionId":"ID","message":{"content":[{"type":"text","text":"answer"}]}}
{"type":"api-request-blob","timestamp":"2026-01-01T00:00:04Z","sessionId":"ID","message":{"content":"answer"}}
{"type":"assistant","timestamp":"2026-01-01T00:00:05Z","sessionId":"different","message":{"content":"not ours"}}
{"type":"user","sessionId":"ID","message":{"content":"unplaced"}}
corrupt
`, "ID", fixtureID))
	put(t, filepath.Join(root, "projects", "other", "unrelated.jsonl"), `unrelated, malformed`)
	r, err := (Locations{Claude: root}).Read(t.Context(), "claude", "id", fixtureID)
	assertRecords(t, r, err, []Kind{Received, ToolCall, ToolResult, Sent}, []string{"question", `Read {"path":"fixture.txt"}`, "contents", "answer"}, 2, 1)
}

func TestCodexRequiresEmbeddedSessionIdentityAndCanonicalEvents(t *testing.T) {
	root := t.TempDir()
	loc := Locations{Codex: root}
	path := filepath.Join(root, "archived_sessions", "rollout-fixture-"+fixtureID+".jsonl")
	put(t, path, `{"type":"session_meta","payload":{"id":"different"}}`)
	if _, err := loc.Read(t.Context(), "codex", "id", fixtureID); !errors.Is(err, ErrFormat) {
		t.Fatalf("accepted a different session: %v", err)
	}
	put(t, path, strings.ReplaceAll(`
{"type":"session_meta","payload":{"id":"ID"}}
{"type":"response_item","timestamp":"2026-01-01T00:00:00Z","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"question"}]}}
{"type":"response_item","timestamp":"2026-01-01T00:00:01Z","payload":{"type":"reasoning","summary":[{"text":"private"}]}}
{"type":"event_msg","timestamp":"2026-01-01T00:00:02Z","payload":{"type":"token_count","info":{"total":100}}}
{"type":"response_item","timestamp":"2026-01-01T00:00:03Z","payload":{"type":"custom_tool_call","name":"edit","input":"change fixture"}}
{"type":"response_item","timestamp":"2026-01-01T00:00:04Z","payload":{"type":"custom_tool_call_output","output":"changed"}}
{"type":"response_item","timestamp":"2026-01-01T00:00:05Z","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"answer"}]}}
{"type":"response_item","timestamp":"bad time","payload":{"type":"function_call","name":"read","arguments":"{}"}}
{"type":"response_item","timestamp":"2026-01-01T00:00:07Z","payload":{"type":"message","role":"assistant","content":[{"type":"output_text"}]}}
`, "ID", fixtureID))
	r, err := loc.Read(t.Context(), "codex", "id", fixtureID)
	assertRecords(t, r, err, []Kind{Received, ToolCall, ToolResult, Sent}, []string{"question", "edit change fixture", "changed", "answer"}, 1, 1)
}

func TestOpenCodeUsesToolTimesAndExactSQLSession(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fixture db.sqlite")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.ExecContext(t.Context(), `
		CREATE TABLE session (id TEXT PRIMARY KEY);
		CREATE TABLE message (id TEXT PRIMARY KEY, session_id TEXT, data TEXT);
		CREATE TABLE part (id TEXT PRIMARY KEY, session_id TEXT, message_id TEXT, time_created INTEGER, data TEXT);
		INSERT INTO session VALUES ('ses_fixture'), ('ses_other');
		INSERT INTO message VALUES ('m1','ses_fixture','{"role":"assistant","tokens":987}'), ('m2','ses_other','{"role":"user"}');
		INSERT INTO part VALUES
			('p1','ses_fixture','m1',1700000000000,'{"type":"tool","tool":"read","state":{"status":"completed","input":{"file":"fixture.txt"},"output":"contents","time":{"start":1700000000123,"end":1700000000456}}}'),
			('p2','ses_fixture','m1',1700000000500,'{"type":"reasoning","text":"private"}'),
			('p3','ses_fixture','m1',1700000000600,'{"type":"text","text":"answer"}'),
			('p4','ses_fixture','m1',NULL,'{"type":"text","text":"unplaced"}'),
			('p5','ses_fixture','m1',1700000000650,'{"type":"text"}'),
			('p6','ses_other','m2',1700000000600,'{"type":"text","text":"not ours"}');`)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	loc := Locations{OpenCode: path}
	r, err := loc.Read(t.Context(), "opencode", "id", "ses_fixture")
	assertRecords(t, r, err, []Kind{ToolCall, ToolResult, Sent}, []string{`read {"file":"fixture.txt"}`, "contents", "answer"}, 1, 1)
	if r.Events[0].At.UnixMilli() != 1700000000123 || r.Events[1].At.UnixMilli() != 1700000000456 {
		t.Fatalf("tool times were replaced by creation time: %+v", r.Events)
	}
	if _, err := loc.Read(t.Context(), "opencode", "id", "' OR 1=1 --"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("missing session: %v", err)
	}
}

func assertRecords(t *testing.T, got Records, err error, kinds []Kind, bodies []string, malformed, untimed int) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	var gotKinds []Kind
	var gotBodies []string
	for _, event := range got.Events {
		gotKinds = append(gotKinds, event.Kind)
		gotBodies = append(gotBodies, event.Body)
	}
	if !slices.Equal(gotKinds, kinds) || !slices.Equal(gotBodies, bodies) || got.Malformed != malformed || got.NoTimestamp != untimed {
		t.Fatalf("unexpected records %+v", got)
	}
}

func put(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}
