package agentcli

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/rexclient/rexrules"
)

const agyFixtureID = "11111111-2222-3333-4444-555555555555"

func TestAgyLaunchPreparesPrivateWorkspaceForEachAttempt(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	state := filepath.Join(t.TempDir(), "state with ' quote")
	t.Setenv("XDG_STATE_HOME", state)
	member := LaunchInput{Kind: agentkind.FromProfile("agy"), Short: "lead", Cwd: t.TempDir(), Args: []string{"--model", "fixture"}}
	member.Signal = Wire(member, "demo", Here{})
	if !member.Signal.Wired {
		t.Fatal("agy has no turn hook")
	}
	const attempt = "fixture-attempt"
	dir := filepath.Join(state, "hergy")
	workspace := filepath.Join(agyAttemptDir(dir, attempt), "workspace")
	wantArgs := []string{"__rex-agy", dir, attempt, "--conversation", agyFixtureID,
		"--add-dir", workspace, "--model", "fixture"}
	member.ResumeArgs = []string{"--conversation", agyFixtureID}
	env := map[string]string{EnvRexResumeToken: "profile-placeholder"}
	program, err := Lookup(agentkind.FromProfile("agy")).Plan(Invocation{
		Member: member, Instance: "demo", Generation: "fixture-generation", Attempt: attempt, Env: env,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(program.Command[1:], wantArgs) {
		t.Fatalf("launcher argv = %q; want %q", program.Command, wantArgs)
	}
	if _, ok := env[EnvRexResumeToken]; ok {
		t.Fatal("profile may override the terminal credential")
	}
	hooksFile := filepath.Join(workspace, ".agents", "hooks.json")
	for path, mode := range map[string]fs.FileMode{
		filepath.Join(dir, "rex-agy"): 0o700, agyAttemptDir(dir, attempt): 0o700,
		workspace: 0o700, filepath.Dir(hooksFile): 0o700, hooksFile: 0o600,
	} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != mode {
			t.Fatalf("%s has mode %o; want %o", filepath.Base(path), info.Mode().Perm(), mode)
		}
	}
	raw, err := os.ReadFile(hooksFile)
	if err != nil {
		t.Fatal(err)
	}
	var hooks map[string]map[string][]agyCommand
	if err := json.Unmarshal(raw, &hooks); err != nil {
		t.Fatal(err)
	}
	wantCommand := shellWords("/usr/bin/env", "HERGY_REX_GENERATION=fixture-generation",
		"HERGY_REX_ATTEMPT="+attempt, "XDG_STATE_HOME="+state,
		program.Command[0], "turn-done", "demo", "lead")
	if !slices.Equal(hooks["hergy"]["Stop"], []agyCommand{{Type: "command", Command: wantCommand}}) {
		t.Fatalf("hook = %q; want %s", raw, wantCommand)
	}
	for _, path := range []string{filepath.Join(home, ".gemini"), filepath.Join(member.Cwd, ".agents")} {
		if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("settings path appeared: %s (%v)", filepath.Base(path), err)
		}
	}
	if err := Lookup(agentkind.FromProfile("agy")).Forget(dir, attempt); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(workspace); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("closed workspace remains: %v", err)
	}
	if err := Lookup(agentkind.FromProfile("agy")).Forget(dir, attempt); err != nil {
		t.Fatal(err)
	}
}

func TestAgyResumeRequiresTheMembersExactConversationFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	dir := filepath.Join(home, ".gemini", "antigravity-cli", "conversations")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, agyFixtureID+".db"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	resume, ok := Lookup(agentkind.FromProfile("agy")).Resume()
	if !ok {
		t.Fatal("agy cannot resume")
	}
	start := SessionEnvironment{Env: map[string]string{"HOME": home}}
	found, err := resume.Find(t.Context(), start, []string{"../outside", "22222222-2222-3333-4444-555555555555", agyFixtureID})
	if err != nil || len(found) != 1 || !found[agyFixtureID] {
		t.Fatalf("resume storage = %v, %v", found, err)
	}
	if args := resume.Args(agyFixtureID); !slices.Equal(args, []string{"--conversation", agyFixtureID}) {
		t.Fatalf("resume args = %q", args)
	}
}

func TestAgyResumeReportUsesDirectArgvAndTheLaunchOwnersCredential(t *testing.T) {
	t.Setenv(EnvRexResumeToken, "")
	dir := t.TempDir()
	const pid = 42
	record := rexCredential{Token: strings.Repeat("x", 32), Cwd: "/fixture", PID: pid, Args: []string{"--add-dir", "/workspace", "--model", "fixture"}}
	const attempt = "test-attempt"
	if err := saveRexCredential(dir, attempt, record); err != nil {
		t.Fatal(err)
	}
	notice := SavedTurn{StateDir: dir, Attempt: attempt, SessionID: agyFixtureID, At: time.Unix(123, 0)}
	var frame string
	reportAgyTurn(notice, pid, func(raw []byte) bool { frame = string(raw); return true })
	_, fields, _ := strings.Cut(frame, ":argv=")
	rawArgs, _, _ := strings.Cut(fields, ":cwd=")
	var args []string
	for value := range strings.SplitSeq(rawArgs, ",") {
		arg, err := base64.StdEncoding.DecodeString(value)
		if err != nil {
			t.Fatal(err)
		}
		args = append(args, string(arg))
	}
	want := append([]string{"agy", "--conversation", agyFixtureID}, record.Args...)
	if !slices.Equal(args, want) || strings.Contains(frame, record.Token) {
		t.Fatalf("resume argv = %q, want %q", args, want)
	}
	reportAgyTurn(notice, pid+1, func([]byte) bool { t.Error("a different process reported"); return false })
}

func TestAgyReportsResumeOnceAfterRexRestoresTheProcess(t *testing.T) {
	dir := t.TempDir()
	const attempt = "restore-attempt"
	const firstPID, resumedPID = 42, 73
	record := rexCredential{Token: strings.Repeat("x", 32), Cwd: "/fixture", PID: firstPID,
		Args: []string{"--add-dir", "/fixture/workspace", "--model", "fixture"}}
	if err := saveRexCredential(dir, attempt, record); err != nil {
		t.Fatal(err)
	}
	t.Setenv(EnvRexResumeToken, "")
	now := time.Unix(123, 0)
	turn := SavedTurn{StateDir: dir, Attempt: attempt, SessionID: agyFixtureID, At: now, Recorded: true}
	var frames [][]byte
	send := func(frame []byte) bool { frames = append(frames, frame); return true }

	reportAgyTurn(turn, firstPID, send)
	if len(frames) != 1 || !strings.Contains(string(frames[0]), "pid=42:") {
		t.Fatalf("first process reports = %d; want one", len(frames))
	}
	turn.At = now.Add(time.Second)
	reportAgyTurn(turn, resumedPID, send)
	if len(frames) != 1 {
		t.Fatalf("restored process without a credential reported")
	}

	replacement := strings.Repeat("y", 32)
	t.Setenv(EnvRexResumeToken, replacement)
	reportAgyTurn(turn, resumedPID, send)
	want := rexResumeFrame(append([]string{"agy", "--conversation", agyFixtureID}, record.Args...), record.Cwd, replacement, resumedPID, turn.At)
	if len(frames) != 2 || string(frames[1]) != string(want) {
		t.Fatalf("restored process reports = %d; want one new report using the restored PID and credential", len(frames))
	}
	turn.At = now.Add(2 * time.Second)
	reportAgyTurn(turn, resumedPID, send)
	if len(frames) != 2 {
		t.Fatalf("next turn reported the same restored invocation again")
	}
}

func TestAgyRexResumeRuleCoversPlan(t *testing.T) {
	checkRexResumePlan(t, agentkind.FromProfile("agy"), []string{"--model", "fixture"}, func(Here) rexrules.Rule {
		return rexrules.Rule{
			Name: "agy", Detect: true,
			Command: []rexrules.Word{rexrules.Literal("agy"), rexrules.Literal("--conversation"), rexrules.UUID()},
		}
	}, nil)
}
