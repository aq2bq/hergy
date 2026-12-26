package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/options"
)

func TestMemberCommandsDispatchParsedSelection(t *testing.T) {
	f, root := newCLIRex(t)
	mustRun(t, "new", "demo")
	window := cliWindow(1, "alias", cliBlock(1, "alias-lead", "idle"))
	registerCLIRun(t, f.proj, "alias", "demo", window)
	placeCLIWindows(t, root, window)

	t.Run("status", func(t *testing.T) {
		out := mustRun(t, "status", "alias", "--json")
		var got statusJSONInstance
		if err := json.Unmarshal([]byte(out), &got); err != nil {
			t.Fatal(err)
		}
		if got.Instance != "alias" || len(got.Members) != 2 || got.Members[0].Name != "alias-lead" ||
			!got.Members[0].Live || got.Members[1].Live {
			t.Errorf("wrong status for the named run: %s", out)
		}
	})
	t.Run("down", func(t *testing.T) {
		out := mustRun(t, "down", "alias", "--dry")
		wantCLIContains(t, out, "alias-lead: would close", "alias-builder: would skip", "next: down alias")
	})
	t.Run("refresh", func(t *testing.T) {
		out := mustRun(t, "refresh", "lead", "--team", "alias", "--dry")
		wantCLIContains(t, out, "mode: restart", "member: alias-lead", "next: refresh lead --team alias")
		if strings.Contains(out, "member: alias-builder") {
			t.Errorf("refresh planned an unselected member: %s", out)
		}
	})
	t.Run("reprompt", func(t *testing.T) {
		out := mustRun(t, "reprompt", "--all", "--team", "alias", "--dry")
		wantCLIContains(t, out, "mode: reprompt", "member: alias-lead", "member: alias-builder", "next: reprompt --all --team alias")
	})
	t.Run("nudge", func(t *testing.T) {
		out := mustRun(t, "nudge", "lead", "continue this work", "--team", "alias", "--dry")
		wantLines(t, out, "would send to alias-lead: From the human: continue this work")
	})
	t.Run("stop", func(t *testing.T) {
		wantLines(t, mustRun(t, "stop", "lead", "--team", "alias", "--dry"), "would stop alias-lead")
	})
	t.Run("tell", func(t *testing.T) {
		out := mustRun(t, "tell", "builder", "fixture message", "--from", "lead", "--team", "alias", "--dry")
		wantLines(t, out, "would send to alias-builder: From alias-lead: fixture message")
	})
	t.Run("apply", func(t *testing.T) {
		out := mustRun(t, "apply", "builder", "--team", "alias", "--dry", "--json")
		var plan jsonApplyList
		if err := json.Unmarshal([]byte(out), &plan); err != nil {
			t.Fatal(err)
		}
		if plan.Count != 1 || len(plan.Instances) != 1 || plan.Instances[0].Instance != "alias" ||
			len(plan.Instances[0].Members) != 1 || plan.Instances[0].Members[0].Name != "alias-builder" ||
			plan.Instances[0].Members[0].How != "start" {
			t.Fatalf("apply did not plan the selected member: %s", out)
		}
	})
	onlyCLIRexReads(t, root)
	t.Run("focus", func(t *testing.T) {
		mustRun(t, "focus", "lead", "--team", "alias")
		wantLines(t, readFile(t, filepath.Join(root, "calls")), "focus")
	})
	t.Run("turns", func(t *testing.T) {
		writeFile(t, filepath.Join(f.state, "hergy", "turns", "alias.log"), "fixture turn\n")
		t.Chdir(t.TempDir())
		out := mustRun(t, "turns", "alias", "-C", f.proj, "--lang", "ja", "--log")
		wantLines(t, out, "fixture turn")
	})
}

func TestTurnDoneDispatchUsesParsedMemberAndPayload(t *testing.T) {
	f := newFixture(t)
	block := cliBlock(1, "alias-lead", "idle")
	registerCLIRun(t, f.proj, "alias", "demo", cliWindow(1, "alias", block))
	var registration struct {
		Generation string `json:"Generation"`
		Attempts   map[string]struct {
			ID string `json:"ID"`
		} `json:"rex_attempts"`
	}
	raw := readFile(t, filepath.Join(f.state, "hergy", "teams", "alias.json"))
	if err := json.Unmarshal([]byte(raw), &registration); err != nil {
		t.Fatal(err)
	}
	attempt := registration.Attempts["alias-lead"].ID
	if registration.Generation == "" || attempt == "" {
		t.Fatal("fixture run has no placed attempt")
	}
	t.Setenv("HERGY_REX_GENERATION", registration.Generation)
	t.Setenv("HERGY_REX_ATTEMPT", attempt)
	t.Setenv("REX_BLOCK", block.ID)
	const payload = `{"session_id":"fixture-session","hook_event_name":"Stop","stop_hook_active":false,"last_assistant_message":"fixture reply"}`
	if out := mustRun(t, "turn-done", "alias", "lead", payload); out != "" {
		t.Errorf("turn-done stdout = %q", out)
	}
	dir := filepath.Join(f.state, "hergy", "turns", "alias.signals")
	signals, err := os.ReadDir(dir)
	if err != nil || len(signals) != 1 {
		t.Fatalf("signals for alias: %v (%v)", signals, err)
	}
	var signal struct {
		Member string `json:"Member"`
		Text   string `json:"Text"`
		Source string `json:"Source"`
	}
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(dir, signals[0].Name()))), &signal); err != nil {
		t.Fatal(err)
	}
	if signal.Member != "lead" || signal.Text != "fixture reply" || signal.Source != "claude" {
		t.Errorf("turn-done signal = %+v", signal)
	}
}

func TestServeDispatchUsesParsedPortAndNoOpen(t *testing.T) {
	newFixture(t)
	initLocales(t)
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	_, port, err := net.SplitHostPort(listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	browser := openBrowser
	t.Cleanup(func() { openBrowser = browser })
	openBrowser = func(url string) error {
		t.Errorf("serve --no-open tried to open %s", url)
		return nil
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	env := serveEnv(t)
	serve := func(port string) (string, string, error) {
		t.Helper()
		opts, err := options.Read([]string{"serve", "--port", port, "--no-open"}).Command()
		if err != nil {
			t.Fatal(err)
		}
		var stdout, stderr bytes.Buffer
		err = dispatch(ctx, env, opts, nil, &stdout, &stderr)
		return stdout.String(), stderr.String(), err
	}

	if _, _, err := serve(port); err == nil || !strings.Contains(err.Error(), "cannot listen on "+listener.Addr().String()) {
		t.Fatalf("serve ignored --port %s: %v", port, err)
	}
	stdout, stderr, err := serve("0")
	if err != nil {
		t.Fatal(err)
	}
	_, value, ok := strings.Cut(strings.TrimSpace(stdout), "http://127.0.0.1:")
	gotPort, parseErr := strconv.Atoi(value)
	if !ok || parseErr != nil || gotPort <= 0 || stderr != "" {
		t.Errorf("serve --port 0 stdout = %q, stderr = %q", stdout, stderr)
	}
}
