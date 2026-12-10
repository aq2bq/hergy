package herdr

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"

	"github.com/aq2bq/hergy/internal/ops/internal/protocol"
	"github.com/aq2bq/hergy/internal/ops/internal/transcript"
)

func TestConfirmPrompt(t *testing.T) {
	for _, tc := range []struct {
		name    string
		answers []string
		calls   int
		failure string
	}{
		{"first", []string{""}, 1, ""},
		{"retry", []string{"agent_prompt_stalled", ""}, 2, ""},
		{"stalled", []string{"agent_prompt_stalled", "agent_prompt_stalled"}, 2, "agent_prompt_stalled"},
		{"blocked", []string{"agent_blocked", "agent_blocked"}, 2, "agent_blocked"},
		{"timeout", []string{"timeout", "timeout"}, 2, "timeout"},
		{"send-failure", []string{"send_failed", "send_failed"}, 2, "send_failed"},
		{"last-answer", []string{"agent_prompt_stalled", "send_failed"}, 2, "send_failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			port := &fakePort{}
			port.reply = func(n int, _ []string) (map[string]any, error) {
				code := tc.answers[n-1]
				if code != "" {
					return nil, herdrFailure(code)
				}
				return map[string]any{}, nil
			}
			err := New(port).ConfirmPrompt(fixtureSeen("recipient"), "identical text")
			if protocol.ErrorCode(err) != tc.failure {
				t.Fatalf("last answer=%v, want %s", err, tc.failure)
			}
			if (err == nil) != (tc.failure == "") {
				t.Fatalf("error=%v", err)
			}
			if len(port.calls) != tc.calls {
				t.Fatalf("calls=%q", port.calls)
			}
			for _, args := range port.calls {
				if !slices.Equal(args, []string{"agent", "prompt", "recipient", "identical text", "--wait", "--until", "working", "--timeout", "5000"}) {
					t.Fatalf("wrong receipt request: %q", args)
				}
			}
		})
	}
}

// shownPort is a pane as hergy reads it after it handed a text: one screen per
// reading, the last one repeated. It fixes the order of herdr's answers and the
// pane's drawing.
type shownPort struct {
	before   string
	screens  []string // "" is a reading herdr fails
	prompted bool
	reads    int
	session  map[string]any
}

func (p *shownPort) Verify(string) error { return nil }

func (p *shownPort) JSON(args ...string) (map[string]any, error) {
	if len(args) >= 4 && args[0] == "agent" && args[1] == "prompt" {
		p.prompted = true
	}
	if slices.Equal(args, []string{"agent", "get", "demo-dev"}) {
		return map[string]any{"agent": map[string]any{
			"name": "demo-dev", "agent": "codex", "agent_session": p.session,
		}}, nil
	}
	return map[string]any{}, nil
}

func (p *shownPort) Text(...string) (string, error) {
	if !p.prompted {
		return p.before, nil
	}
	screen := p.screens[min(p.reads, len(p.screens)-1)]
	p.reads++
	if screen == "" {
		return "", herdrFailure("agent_not_found")
	}
	return screen, nil
}

func TestConfirmShownPrompt(t *testing.T) {
	const (
		prompt = "You are demo-dev of the demo team.\n\n# Rules\n- hand the turn to demo-lead when done\n"
		drawn  = ">_ agent\n› " + prompt
		ready  = ">_ agent ready\n"
		asking = "Folder access\n› 1. Open restricted\n"
	)
	for _, tc := range []struct {
		name   string
		port   shownPort
		prompt string
		unseen bool
		pauses int
	}{
		{name: "drawn and kept", port: shownPort{screens: []string{drawn}}, prompt: prompt},
		{name: "drawn on the third reading", port: shownPort{screens: []string{ready, ready, drawn}}, prompt: prompt, pauses: 2},
		{name: "taken by a question herdr did not report", port: shownPort{before: asking, screens: []string{ready}}, prompt: prompt, unseen: true, pauses: 24},
		{name: "herdr does not know the agent while it takes the answer", port: shownPort{before: asking, screens: []string{"", ready}}, prompt: prompt, unseen: true, pauses: 24},
		{name: "only the last prompt, still on the screen with its answer", port: shownPort{before: drawn + "• ok\n", screens: []string{drawn + "• ok\n› Ask\n"}}, prompt: prompt, unseen: true, pauses: 24},
		{name: "drawn again under the last prompt", port: shownPort{before: drawn + "• ok\n", screens: []string{drawn + "• ok\n" + drawn}}, prompt: prompt},
		{name: "drawn again after the last prompt left the screen", port: shownPort{before: "- hand the turn to demo-lead when done\n• ok\n", screens: []string{"- hand the turn to demo-lead when done\n• Working\n"}}, prompt: prompt},
		{name: "drawn again in a frame, the last prompt gone from the screen", port: shownPort{before: "┃ - hand the turn to demo-lead when done\n┃\n  ok\n", screens: []string{"┃ - hand the turn to demo-lead when done\n┃\n┃ Build\n"}}, prompt: prompt},
		{name: "only the last prompt, in a frame", port: shownPort{before: "┃ - hand the turn to demo-lead when done\n┃\n  ok\n", screens: []string{"┃ - hand the turn to demo-lead when done\n┃\n  ok\n┃\n"}}, prompt: prompt, unseen: true, pauses: 24},
		{name: "a failed reading, then drawn", port: shownPort{screens: []string{"", drawn}}, prompt: prompt, pauses: 1},
		{name: "no line to look for", port: shownPort{screens: []string{ready}}, prompt: "ok"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pauses := 0
			err := New(&tc.port).ConfirmShownPrompt(fixtureSeen("demo-dev"), i18n.AgentText(tc.prompt), time.Now, func(time.Duration) error {
				pauses++
				return nil
			})
			if _, unseen := errors.AsType[*Unseen](err); unseen != tc.unseen || (err != nil) != tc.unseen {
				t.Fatalf("error=%v, want unseen=%v", err, tc.unseen)
			}
			if pauses != tc.pauses {
				t.Fatalf("pauses=%d, want %d", pauses, tc.pauses)
			}
		})
	}
}

func TestConfirmShownPromptUsesThisDeliveryInTheSessionRecord(t *testing.T) {
	const id = "12345678-1234-1234-1234-123456789abc"
	const prompt = "Answer the fixture question.\nHand the turn back when done."
	const ready = ">_ agent ready"
	start := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	session := map[string]any{"source": "fixture", "agent": "codex", "kind": "id", "value": id}
	for _, tc := range []struct {
		name       string
		port       shownPort
		times      []time.Time
		arrives    bool
		wantUnseen bool
		wantPauses int
	}{
		{"folder access took the prompt", shownPort{before: "Folder access", screens: []string{ready}, session: session}, nil, false, true, 24},
		{"reference and user row arrive on the next poll", shownPort{screens: []string{ready}}, nil, true, false, 1},
		{"no reference but the screen shows receipt", shownPort{screens: []string{ready, prompt}}, nil, false, false, 1},
		{"only old or simultaneous copies", shownPort{screens: []string{ready}, session: session}, []time.Time{start.Add(-time.Millisecond), start}, false, true, 24},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, "sessions", "rollout-fixture-"+id+".jsonl")
			if err := os.Mkdir(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			writeRows := func(times ...time.Time) {
				t.Helper()
				file, err := os.Create(path)
				if err != nil {
					t.Fatal(err)
				}
				enc := json.NewEncoder(file)
				if err := enc.Encode(map[string]any{"type": "session_meta", "payload": map[string]string{"id": id}}); err != nil {
					t.Fatal(err)
				}
				for _, at := range times {
					if err := enc.Encode(map[string]any{"type": "response_item", "timestamp": at, "payload": map[string]any{
						"type": "message", "role": "user", "content": []map[string]string{{"type": "input_text", "text": prompt}},
					}}); err != nil {
						t.Fatal(err)
					}
				}
				if err := file.Close(); err != nil {
					t.Fatal(err)
				}
			}
			writeRows(tc.times...)
			pauses := 0
			h := New(&tc.port).WithPromptRecords(transcript.Locations{Codex: root})
			err := h.ConfirmShownPrompt(fixtureSeen("demo-dev"), prompt, func() time.Time {
				if tc.port.prompted {
					t.Error("record cutoff taken after sending")
				}
				return start
			}, func(time.Duration) error {
				pauses++
				if tc.arrives {
					tc.port.session = session
					writeRows(start.Add(time.Millisecond))
				}
				return nil
			})
			_, unseen := errors.AsType[*Unseen](err)
			if unseen != tc.wantUnseen || (err != nil) != tc.wantUnseen || pauses != tc.wantPauses {
				t.Fatalf("error=%v, pauses=%d, want unseen=%v and pauses=%d", err, pauses, tc.wantUnseen, tc.wantPauses)
			}
		})
	}
}

func TestConfirmShownPromptAcceptsSessionRecordByPaneID(t *testing.T) {
	const pane = domainname.PaneID("p7")
	const id = "12345678-1234-1234-1234-123456789abc"
	const prompt = "Answer the fixture question."
	const records = `{"type":"session_meta","payload":{"id":"` + id + `"}}
{"type":"response_item","timestamp":"2026-12-08T12:00:00.001Z","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"` + prompt + `"}]}}
`
	root := t.TempDir()
	dir := filepath.Join(root, "sessions")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "rollout-fixture-"+id+".jsonl"), []byte(records), 0o600); err != nil {
		t.Fatal(err)
	}

	port := &fakePort{reply: func(_ int, args []string) (map[string]any, error) {
		if slices.Equal(args, []string{"agent", "get", pane.String()}) {
			return map[string]any{"agent": map[string]any{
				"name": "demo-dev", "pane_id": pane.String(), "agent": "codex",
				"agent_session": map[string]any{"source": "fixture", "agent": "codex", "kind": "id", "value": id},
			}}, nil
		}
		return map[string]any{}, nil
	}}
	h := New(port).WithPromptRecords(transcript.Locations{Codex: root})
	sentAt := time.Date(2026, time.December, 8, 12, 0, 0, 0, time.UTC)
	if err := h.ConfirmShownPrompt(pane, prompt, func() time.Time { return sentAt }, func(time.Duration) error { return nil }); err != nil {
		t.Fatalf("ConfirmShownPrompt(%q) returned %T (%v), want receipt", pane, err, err)
	}
}

func TestPromptProbesAreShortLineStarts(t *testing.T) {
	got := promptProbes("あなたは demo チームの demo-dev です。ロールは developer です。\n\n- a\n最後の行は人間に渡すときの決まりを書いている\n\n")
	want := []string{"あなたは demo チームの d", "最後の行は人間に渡すときの決まり"}
	if !slices.Equal(got, want) {
		t.Fatalf("probes=%q, want %q", got, want)
	}
}
