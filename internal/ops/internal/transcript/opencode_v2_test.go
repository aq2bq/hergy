package transcript

import (
	"database/sql"
	"errors"
	"io/fs"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestOpenCodeV2ReadsItsSessionAndOrdersParts(t *testing.T) {
	loc, _ := openCodeV2Fixture(t)
	got, err := loc.Read(t.Context(), "opencode", "id", "fresh")
	assertRecords(t, got, err,
		[]Kind{Received, ToolCall, ToolResult, Sent},
		[]string{`"quoted question"`, `read {"path":"fixture.txt"}`, "line 1\nline 2", "answer"}, 2, 1)
	want := []int64{1000, 2100, 2200, 2200}
	var times []int64
	for _, event := range got.Events {
		times = append(times, event.At.UnixMilli())
	}
	if !slices.Equal(times, want) {
		t.Fatalf("times = %v, want %v", times, want)
	}
}

func TestOpenCodeV2PrefersMigratedRecordsAndFallsBackByID(t *testing.T) {
	loc, db := openCodeV2Fixture(t)
	got, err := loc.Read(t.Context(), "opencode", "id", "migrated")
	assertRecords(t, got, err,
		[]Kind{Received, ToolCall, ToolResult, Sent},
		[]string{"migrated question", `read {"filePath":"fixture.txt"}`, "file missing", "migrated answer"}, 0, 0)
	if !got.Events[3].At.Equal(time.UnixMilli(3300)) {
		t.Fatalf("inline text did not use its message's time: %v", got.Events[3].At)
	}

	got, err = loc.Read(t.Context(), "opencode", "id", "legacy-only")
	assertRecords(t, got, err, []Kind{Received}, []string{"legacy question"}, 0, 0)
	if _, err := loc.Read(t.Context(), "opencode", "id", "missing"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("missing session = %v", err)
	}
	if _, err := db.ExecContext(t.Context(), "DROP TABLE session_part"); err != nil {
		t.Fatal(err)
	}
	if _, err := loc.Read(t.Context(), "opencode", "id", "migrated"); !errors.Is(err, ErrFormat) {
		t.Fatalf("unreadable V2 session fell back to its old copy: %v", err)
	}
}

func openCodeV2Fixture(t *testing.T) (Locations, *sql.DB) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "fixture.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.ExecContext(t.Context(), `
CREATE TABLE session_v2 (id TEXT PRIMARY KEY, cost REAL, tokens_input INTEGER);
CREATE TABLE session_message (id TEXT, session_id TEXT, type TEXT, seq INTEGER, time_created INTEGER, data TEXT);
CREATE TABLE session_part (message_id TEXT, session_id TEXT, ordinal INTEGER, type TEXT, time_created INTEGER, data TEXT);
INSERT INTO session_v2 VALUES ('fresh', 1, 9999), ('migrated', 1, 9999);
INSERT INTO session_message VALUES
	('a', 'fresh', 'assistant', 3, 2000, '{"content":[],"cost":1,"tokens":{"input":9999}}'),
	('u', 'fresh', 'user', 0, 1000, '{"text":"\"quoted question\"","files":[]}'),
	('bad', 'fresh', 'user', 1, 1001, '{'),
	('unplaced', 'fresh', 'user', 2, NULL, '{"text":"unplaced","files":[]}'),
	('i', 'fresh', 'idle', 4, 2500, '{"outcome":"succeeded"}'),
	('mu', 'migrated', 'user', 0, 2900, '{"text":"\"migrated question\"","time":{"created":2900}}'),
	('ma', 'migrated', 'assistant', 1, 3000, '{"content":[
		{"type":"reasoning","text":"hidden"},
		{"type":"tool","name":"read","state":{"status":"error","input":{"filePath":"fixture.txt"},"error":{"type":"tool.execution","message":"file missing"}},"time":{"created":3100,"completed":3200}}
	]}'),
	('mb', 'migrated', 'assistant', 2, 3300, '{"content":[{"type":"text","text":"migrated answer"}],"tokens":{"input":9999}}'),
	('mc', 'migrated', 'system', 3, 3400, '{"text":"migration note"}');
INSERT INTO session_part VALUES
	('a', 'fresh', 3, 'text', 2200, '{"type":"text","text":"answer"}'),
	('a', 'elsewhere', 0, 'text', 2000, '{"type":"text","text":"other session"}'),
	('a', 'fresh', 0, 'reasoning', 2000, '{"type":"reasoning","text":"hidden"}'),
	('a', 'fresh', 1, 'tool', 2000, '{"type":"tool","name":"read","state":{"status":"completed","input":{"path":"fixture.txt"},"content":[{"type":"text","text":"line 1"},{"type":"text","text":"line 2"}],"metadata":{"tokens":9999}},"time":{"created":2000,"ran":2100,"completed":2200}}'),
	('a', 'fresh', 2, 'text', 2200, '{"type":"text"}');
CREATE TABLE session (id TEXT PRIMARY KEY);
CREATE TABLE message (id TEXT, session_id TEXT, data TEXT);
CREATE TABLE part (id TEXT, session_id TEXT, message_id TEXT, time_created INTEGER, data TEXT);
INSERT INTO session VALUES ('legacy-only'), ('migrated');
INSERT INTO message VALUES ('old', 'legacy-only', '{"role":"user"}'), ('copy','migrated','{"role":"user"}');
INSERT INTO part VALUES
	('p', 'legacy-only', 'old', 1000, '{"type":"text","text":"legacy question"}'),
	('p-copy', 'migrated', 'copy', 1000, '{"type":"text","text":"obsolete copy"}');
`)
	if err != nil {
		t.Fatal(err)
	}
	return Locations{OpenCode: path}, db
}
