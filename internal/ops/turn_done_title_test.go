package ops

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/ops/internal/screenlog"
	"github.com/aq2bq/hergy/internal/ops/internal/turns"
)

const codexTitleNotify = `{"type":"agent-turn-complete","thread-id":"99999999-2222-3333-4444-555555555555","input-messages":["Generate a concise, single-line task title for the task"],"last-assistant-message":"test title"}`

func TestHerdrCodexTitleDoesNotChangeRecordedSession(t *testing.T) {
	f := newTurnsFixture(t)
	t.Setenv("HERGY_REX_GENERATION", "")
	t.Setenv("HERGY_REX_ATTEMPT", "")
	dir, err := screenlog.DefaultDir()
	if err != nil {
		t.Fatal(err)
	}
	project := projectPath(t.TempDir())
	writeFile(t, filepath.Join(dir, "sessions", "demo.jsonl"),
		`{"team":"demo","project":"`+project.String()+`","generation":"run","phase":"started","herdr":"demo-lead","kind":"codex","reference":{"source":"herdr:codex","agent":"codex","kind":"id","value":"conversation"}}`+"\n")
	if err := TurnDone(TurnDoneInput{Team: "demo", Member: "lead", Payload: codexTitleNotify, Now: func() time.Time { return f.now }}); err != nil {
		t.Fatal(err)
	}
	log, err := openSessionLog()
	if err != nil {
		t.Fatal(err)
	}
	refs, err := log.LatestMemberSessions(fixtureDemoTeam(), project)
	if err != nil || refs["demo-lead"].Value != "conversation" {
		t.Fatalf("conversation = %+v, %v", refs, err)
	}
	path := turns.SignalDir(dir, "demo")
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("title turn wrote signals: %v", err)
	}
}
