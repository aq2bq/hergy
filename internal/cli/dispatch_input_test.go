package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"slices"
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
		var plan downPlan
		out = mustRun(t, "down", "alias", "--dry", "--json")
		if err := json.Unmarshal([]byte(out), &plan); err != nil || plan.Instance != "alias" {
			t.Fatalf("down plan = %s (%v)", out, err)
		}
	})
	t.Run("refresh", func(t *testing.T) {
		out := mustRun(t, "refresh", "lead", "--team", "alias", "--dry")
		wantCLIContains(t, out, "mode: restart", "member: alias-lead", "next: refresh lead --team alias")
		if strings.Contains(out, "member: alias-builder") {
			t.Errorf("refresh planned an unselected member: %s", out)
		}
		verifyMemberPlan(t, mustRun(t, "refresh", "lead", "--team", "alias", "--timeout", "5432", "--dry", "--json"),
			"restart", 5432, "alias-lead")
		_, stderr, code := run("refresh", "--all", "--team", "alias", "--dry")
		if code != 1 {
			t.Fatalf("refresh --all should report the member without a pane, exit %d", code)
		}
		wantCLIContains(t, stderr, "builder has no pane")
	})
	t.Run("reprompt", func(t *testing.T) {
		out := mustRun(t, "reprompt", "--all", "--team", "alias", "--dry")
		wantCLIContains(t, out, "mode: reprompt", "member: alias-lead", "member: alias-builder", "next: reprompt --all --team alias")
		verifyMemberPlan(t, mustRun(t, "reprompt", "lead", "--team", "alias", "--dry", "--json"),
			"reprompt", options.DefaultTimeoutMS, "alias-lead")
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
		argv := []string{"apply", "builder", "--team", "alias", "--timeout", "5432", "--dry", "--json"}
		parsed, err := options.Read(argv).Command()
		if err != nil {
			t.Fatal(err)
		}
		if request := applyRequest(parsed.(*options.Apply)); request.Timeout != 5432 {
			t.Errorf("apply request timeout = %d ms, want 5432", request.Timeout)
		}
		out := mustRun(t, argv...)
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

func verifyMemberPlan(t *testing.T, output, mode string, timeout int, members ...string) {
	t.Helper()
	var plan struct {
		Mode    string `json:"mode"`
		Timeout int    `json:"startup_timeout_ms"`
		Members []struct {
			Name string `json:"Name"`
		} `json:"members"`
	}
	if err := json.Unmarshal([]byte(output), &plan); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, member := range plan.Members {
		names = append(names, member.Name)
	}
	if plan.Mode != mode || plan.Timeout != timeout || !slices.Equal(names, members) {
		t.Errorf("plan = %s, want %s with members %v and timeout %d ms", output, mode, members, timeout)
	}
}

func TestRemoteUpDispatchUsesParsedDestination(t *testing.T) {
	f := newFixture(t)
	trace := filepath.Join(f.cfg, "rex-args")
	t.Setenv("HERGY_CLI_TEST_REX_ARGS", trace)
	// Record Rex's argv and stop at session creation. The fixture never runs
	// the command that a live Rex would launch on the remote host.
	if err := os.WriteFile(filepath.Join(os.Getenv("REX_BIN_DIR"), "rex"), []byte(`#!/bin/sh
shift 2 # Rex client global flags
case "$3" in
ls) printf '%s\n' '{"Sessions":[]}' ;;
new) printf '%s\n' "$@" > "$HERGY_CLI_TEST_REX_ARGS"; exit 1 ;;
*) exit 2 ;;
esac
`), 0o700); err != nil {
		t.Fatal(err)
	}
	_, stderr, code := run("up", "sample", "--as", "alias", "--session", "fixture-next", "--host", "fixture-remote",
		"-C", "/remote/project", "--timeout", "5432", "--lang", "ja")
	if code == 0 {
		t.Fatal("up should report the fixture's refused session creation")
	}
	if _, err := os.Stat(trace); err != nil {
		t.Fatalf("fixture did not record the Rex start: %v (%s)", err, stderr)
	}
	wantLines(t, readFile(t, trace), "-S", "fixture-remote", "new", "fixture-next", "--keep-open", "--json", "--interactive",
		"--cwd", "/remote/project", "--env", "HERGY_UP_NEW_REX_SESSION=1", "--", "hergy", "up", "sample", "--as", "alias",
		"--timeout", "5432", "--lang", "ja")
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

func TestEveryProjectFlagReachesTheCommandEnvironment(t *testing.T) {
	f := newFixture(t)
	t.Chdir(t.TempDir())
	initLocales(t)
	// The synopsis comes from the same Spec rows that accept -C.
	needsWords := map[string][]string{
		"new": {"sample"}, "show": {"sample"},
		"refresh": {"lead"}, "reprompt": {"lead"}, "focus": {"lead"},
		"nudge": {"lead"}, "stop": {"lead"}, "tell": {"human"},
		"hire": {"helper", "--purpose", "research", "--task", "read"},
	}
	for _, command := range options.Commands() {
		if !strings.Contains(options.Synopsis(command, "en"), "[-C ") {
			continue
		}
		t.Run(command, func(t *testing.T) {
			argv := append([]string{command}, needsWords[command]...)
			opts, err := options.Read(append(argv, "-C", f.proj)).Command()
			if err != nil {
				t.Fatal(err)
			}
			env, err := commandEnvironment(opts, nil)
			if err != nil {
				t.Fatal(err)
			}
			if got := env.ProjectRoot.String(); got != f.proj {
				t.Errorf("command environment project = %q, want %q", got, f.proj)
			}
		})
	}
}
