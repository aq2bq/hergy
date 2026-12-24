package ops

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	harness "github.com/aq2bq/hergy/internal/agentcli"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/screenlog"
	"github.com/aq2bq/hergy/internal/turntaking"
	turnfile "github.com/aq2bq/hergy/internal/turntaking/statefile"
)

func TestWatcherIgnoresInternalCodexThreadsDuringSuccessiveTurns(t *testing.T) {
	f := newTurnsFixture(t)
	a := f.register(t)
	codexHome := t.TempDir()
	t.Setenv("CODEX_HOME", codexHome)
	t.Setenv(harness.EnvNotifyThen, "")
	t.Setenv(harness.EnvRexResumeToken, "")
	t.Setenv(harness.EnvRexGeneration, f.w.generation.String())
	t.Setenv(harness.EnvRexAttempt, a.ID)
	t.Setenv("REX_BLOCK", a.BlockID)
	dir, err := screenlog.DefaultDir()
	if err != nil {
		t.Fatal(err)
	}
	f.w.signals = turnfile.SignalDir(dir, "demo")
	f.w.terminal = &reportedTurnPrompt{}
	const conversation = "11111111-2222-4333-8444-555555555555"
	const internal = "22222222-3333-4444-8555-666666666666"
	writeCodexTurnRollout(t, codexHome, conversation)

	notify := func(id, reply string) {
		t.Helper()
		payload, err := json.Marshal(map[string]string{
			"type": "agent-turn-complete", "thread-id": id, "last-assistant-message": reply,
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := TurnDone(TurnDoneInput{Team: "demo", Member: "lead", Payload: string(payload), Now: f.w.clock}); err != nil {
			t.Fatal(err)
		}
	}
	snapshot := func() []byte {
		t.Helper()
		raw, err := os.ReadFile(f.w.watch.Path)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	reject := func() {
		t.Helper()
		before := snapshot()
		f.now = f.now.Add(time.Second)
		notify(internal, "turn completion from an internal thread")
		f.w.tick()
		if !bytes.Equal(snapshot(), before) {
			t.Fatal("internal thread changed the saved turn model")
		}
	}

	f.set("demo-lead", "idle", 1)
	f.w.tick()
	f.now = f.now.Add(time.Second)
	f.set("demo-lead", "working", 2)
	f.w.tick()
	first := f.w.watch.Team().NamedMember("lead").Agent().CurrentTurn()
	if first == nil {
		t.Fatal("expected an open first turn")
	}
	reject()
	f.now = f.now.Add(time.Second)
	f.set("demo-lead", "idle", 3)
	notify(conversation, "first reply")
	f.w.tick()
	if end := first.End(); end == nil || end.Route != turntaking.TurnDone || first.Reply() != "first reply" {
		t.Fatal("a hook for the stored conversation did not end the first turn")
	}

	f.now = f.now.Add(time.Second)
	if err := turnfile.WriteTell(f.w.tells, turnfile.Tell{From: "builder", To: "lead", At: f.now}); err != nil {
		t.Fatal(err)
	}
	f.set("demo-lead", "working", 4)
	f.w.tick()
	second := f.w.watch.Team().NamedMember("lead").Agent().CurrentTurn()
	handoffs := f.w.watch.Team().Handoffs()
	if second == nil || second == first || len(handoffs) != 1 || handoffs[0].Turn() != second {
		t.Fatal("expected a new turn with its own handoff")
	}
	reject()
	if second.End() != nil || handoffs[0].State() != turntaking.Awaiting {
		t.Fatal("internal thread ended the second turn or its handoff")
	}
	run := teamState(t, "demo")
	registration, ok := run.RexAttempt("demo-lead")
	if !ok || registration.SessionID != conversation {
		t.Fatalf("resume conversation changed: %+v", registration)
	}
	log, err := os.ReadFile(turnfile.LogPath(dir, "demo"))
	if err != nil || strings.Count(string(log), i18n.Tf("turns.internal_thread", "lead")) != 2 {
		t.Fatalf("watcher rejection log = %q, %v", log, err)
	}
}
