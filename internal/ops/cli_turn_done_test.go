package ops

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	harness "github.com/aq2bq/hergy/internal/agentcli"
	"github.com/aq2bq/hergy/internal/domain/agentkind"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"

	"github.com/aq2bq/hergy/internal/ops/internal/terminal/rexid" // TestTurnDoneWritesTheHarnessesSignal: Claude Code's Stop hook JSON on stdin
	turnfile "github.com/aq2bq/hergy/internal/turntaking/statefile"
	// becomes one signal in the team's signal directory, with the turn's last
	// reply and which harness spoke (r-378e).
	// TestTurnDoneCallsThePersonsCodexNotifyAfterwards: Codex's JSON comes as one
	// argument; the person's own notify (HERGY_NOTIFY_THEN, from their
	// config.toml) is called with the same argument (d-a70c).
)

func TestTurnDoneWritesTheHarnessesSignal(t *testing.T) {
	f := newFixture(t)
	turnDoneAttempt(t, "lead", "claude")
	stdin := strings.NewReader(`{"session_id":"s","hook_event_name":"Stop","stop_hook_active":false,"last_assistant_message":"積んだ。\n→ spec"}`)
	if got := runWithStdin(t, stdin, "turn-done", "demo", "lead"); strings.TrimSpace(got) != "" {
		t.Errorf("turn-done printed %q, want nothing", got)
	}
	dir := turnfile.SignalDir(filepath.Join(f.state, "hergy"), "demo")
	sigs, err := turnfile.TakeSignals(dir)
	if err != nil || len(sigs) != 1 {
		t.Fatalf("TakeSignals = %+v, %v; want one signal", sigs, err)
	}
	if sigs[0].Member != "lead" || sigs[0].Text != "積んだ。\n→ spec" || sigs[0].Source != "claude" || time.Since(sigs[0].At) > time.Minute {
		t.Errorf("signal = %+v", sigs[0])
	}
	if _, err := runExpectingError(t, strings.NewReader(""), "turn-done", "demo", "lead"); err == nil || !strings.Contains(err.Error(), "turn-done") {
		t.Errorf("an empty payload was taken: %v", err)
	}
}

func TestTurnDoneCallsThePersonsCodexNotifyAfterwards(t *testing.T) {
	f := newFixture(t)
	turnDoneAttempt(t, "dev", "codex")
	called := filepath.Join(f.cfg, "notified.txt")
	script := filepath.Join(f.cfg, "notify.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nprintf '%s|%s' \"$1\" \"$2\" > '"+called+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HERGY_NOTIFY_THEN", `["`+script+`","turn-ended"]`)
	payload := `{"type":"agent-turn-complete","thread-id":"t","last-assistant-message":"pong"}`
	runWithStdin(t, strings.NewReader(""), "turn-done", "demo", "dev", payload)
	sigs, err := turnfile.TakeSignals(turnfile.SignalDir(filepath.Join(f.state, "hergy"), "demo"))
	if err != nil || len(sigs) != 1 || sigs[0].Source != "codex" || sigs[0].Text != "pong" || sigs[0].Member != "dev" {
		t.Fatalf("TakeSignals = %+v, %v", sigs, err)
	}
	assertCodexNotify(t, called, payload)
	if err := os.Remove(called); err != nil {
		t.Fatal(err)
	}
	codexHome := t.TempDir()
	t.Setenv("CODEX_HOME", codexHome)
	if err := os.Mkdir(filepath.Join(codexHome, "sessions"), 0o700); err != nil {
		t.Fatal(err)
	}
	internal := `{"type":"agent-turn-complete","thread-id":"11111111-2222-4333-8444-555555555555","last-assistant-message":"internal reply"}`
	runWithStdin(t, strings.NewReader(""), "turn-done", "demo", "dev", internal)
	if signals, err := turnfile.TakeSignals(turnfile.SignalDir(filepath.Join(f.state, "hergy"), "demo")); err != nil || len(signals) != 0 {
		t.Fatalf("the internal thread wrote signals %+v, %v", signals, err)
	}
	assertCodexNotify(t, called, internal)
}

func assertCodexNotify(t *testing.T, called, payload string) {
	t.Helper()
	var got []byte
	for range 50 {
		var err error
		if got, err = os.ReadFile(called); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if string(got) != "turn-ended|"+payload {
		t.Errorf("the person's notify got %q, want turn-ended and the same JSON", got)
	}
}

func turnDoneAttempt(t *testing.T, member, kind string) {
	t.Helper()
	t.Setenv(harness.EnvRexResumeToken, "")
	store, err := staffingfile.Open()
	if err != nil {
		t.Fatal(err)
	}
	team := fixtureDemoTeam()
	project := projectPath(t.TempDir())
	gen, err := store.Begin(team, staffingfile.LaunchInputs{Project: project, TeamYAML: project, Definition: fixtureDefinitionName(), Workspace: staffingfile.Workspace{ID: testRexSession}})
	if err != nil {
		t.Fatal(err)
	}
	a, err := store.NewRexAttempt(team, gen, "demo-"+member, agentkind.FromProfile(kind))
	if err != nil {
		t.Fatal(err)
	}
	block, _ := rexid.ParseBlock(testRexBlock)
	window, _ := rexid.ParseWindow("window:01a27827-3a5c-74e5-a45d-90b85942a5e0")
	if err := store.PlaceRexAttempt(team, gen, a, window, block); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HERGY_REX_GENERATION", gen.String())
	t.Setenv("HERGY_REX_ATTEMPT", a.ID)
	t.Setenv("REX_BLOCK", block.String())
}

func TestAgyStopOnlySavesTheRootTurnAndNeverReusesAnEarlierReply(t *testing.T) {
	f := newFixture(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	turnDoneAttempt(t, "lead", "agy")
	const id = "11111111-2222-3333-4444-555555555555"
	const child = "22222222-2222-3333-4444-555555555555"
	log := filepath.Join(home, ".gemini", "antigravity-cli", "brain", id, ".system_generated", "logs", "transcript_full.jsonl")
	if err := os.MkdirAll(filepath.Dir(log), 0o700); err != nil {
		t.Fatal(err)
	}
	const before = "{\"type\":\"USER_INPUT\",\"content\":\"old question\"}\n{\"type\":\"PLANNER_RESPONSE\",\"content\":\"old reply\"}\n"
	const input = "{\"type\":\"USER_INPUT\",\"content\":\"latest question\"}\n"
	const after = "{\"type\":\"PLANNER_RESPONSE\",\"content\":\"partial\"}\n{\"type\":\"PLANNER_RESPONSE\",\"content\":\"latest reply\"}\n"
	write := func(content string) {
		t.Helper()
		if err := os.WriteFile(log, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(before + input + after)
	hook := func(conversation, suffix string) {
		t.Helper()
		raw := `{"hookEventName":"Stop","conversationId":"` + conversation + `","rootConversationId":"` + id + `","transcriptPath":"/unrelated/file",` + suffix + "}"
		got := runWithStdin(t, strings.NewReader(raw), "turn-done", "demo", "lead")
		if got != "{\"decision\":\"stop\"}\n" {
			t.Fatalf("Stop output = %q", got)
		}
	}
	signals := func() []turnfile.Signal {
		t.Helper()
		out, err := turnfile.TakeSignals(turnfile.SignalDir(filepath.Join(f.state, "hergy"), "demo"))
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	session := func() string {
		t.Helper()
		store, err := staffingfile.Open()
		if err != nil {
			t.Fatal(err)
		}
		run, _, err := store.Read(fixtureDemoTeam())
		if err != nil {
			t.Fatal(err)
		}
		attempt, _ := run.RexAttempt("demo-lead")
		return attempt.SessionID
	}

	hook(child, `"fullyIdle":true`)
	hook(id, `"fullyIdle":false`)
	hook(id, `"fullyIdle":true,"terminationReason":"USER_CANCELED"`)
	if got := signals(); len(got) != 0 || session() != "" {
		t.Fatalf("ignored Stop saved %v, session %q", got, session())
	}

	hook(id, `"fullyIdle":true`)
	if got := signals(); len(got) != 1 || got[0].Text != "latest reply" || got[0].Source != "agy" || session() != id {
		t.Fatalf("root Stop saved %v, session %q", got, session())
	}
	hook(child, `"fullyIdle":true`)
	if got := signals(); len(got) != 0 || session() != id {
		t.Fatalf("child Stop changed %v, session %q", got, session())
	}

	hook(id, `"fullyIdle":true,"error":"failed"`)
	if got := signals(); len(got) != 1 || got[0].Text != "" {
		t.Fatalf("failed Stop reused a reply: %v", got)
	}
	write(before + input)
	hook(id, `"fullyIdle":true`)
	if got := signals(); len(got) != 1 || got[0].Text != "" {
		t.Fatalf("Stop without a final reply reused an old turn: %v", got)
	}
}
