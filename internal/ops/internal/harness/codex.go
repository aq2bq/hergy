package harness

import (
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/aq2bq/hergy/internal/staffing"

	"github.com/aq2bq/hergy/internal/ops/internal/rexrules"
	"github.com/aq2bq/hergy/internal/ops/internal/screenlog"
	"github.com/aq2bq/hergy/internal/ops/internal/transcript"
)

const codexResumeOption = "resume"

var codexDriver = Driver{
	rexResume: nativeRexResume("codex", codexResumeOption, RexCodexLauncher, codexRexRule, codexRexCommand),
	plan:      planCodex, forget: ForgetRexCredential, entry: launchEntry{name: RexCodexLauncher, run: runRexCodex},
	transcript: readCodexTranscript, resume: nativeResume{codexResumeOption, findCodexSessions},
	hook: Hook{wire: codex, match: matchCodexHook, decode: decodeCodexHook, after: afterCodexTurn},
}

func codexRexRule(Here) rexrules.Rule {
	return rexrules.Rule{
		Name: "codex", BuiltIn: true, Extend: true, Detect: true,
		Command: []rexrules.Word{rexrules.Literal("codex"), rexrules.Literal(codexResumeOption), rexrules.UUID()},
		Flags: rexrules.Keep(
			"-c --config --enable --disable -m --model --local-provider -p --profile -s --sandbox -C --cd --add-dir -a --ask-for-approval",
			"--strict-config --oss --approve-for-me --dangerously-bypass-approvals-and-sandbox --dangerously-bypass-hook-trust --search --no-alt-screen --no-daemon",
		),
	}
}

// EnvNotifyThen carries the original Codex notify command to turn-done.
const EnvNotifyThen = "HERGY_NOTIFY_THEN"

func findCodexSessions(ctx context.Context, start staffing.MemberStart, ids []string) (map[string]bool, error) {
	dir, err := memberStorage(start, "CODEX_HOME", ".codex", "sessions")
	if err != nil {
		return nil, err
	}
	return searchNativeFiles(ctx, dir, ids, 0, transcript.CodexRolloutMatches)
}

// CodexConversationExists checks the hook process's active session store.
// A missing store or an incomplete search returns an error rather than proving
// that the reported thread has no conversation file.
func CodexConversationExists(ctx context.Context, id string) (bool, error) {
	home := CodexHome()
	if home == "" {
		return false, fs.ErrNotExist
	}
	root, err := os.OpenRoot(filepath.Join(home, "sessions"))
	if err != nil {
		return false, err
	}
	defer func() { _ = root.Close() }()
	found := false
	err = fs.WalkDir(root.FS(), ".", func(_ string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if entry.Type().IsRegular() && transcript.CodexRolloutMatches(strings.TrimSuffix(entry.Name(), ".zst"), id) {
			found = true
			return fs.SkipAll
		}
		return nil
	})
	return found, err
}

func readCodexTranscript(ctx context.Context, id string) (transcript.Records, error) {
	return transcript.ReadCodex(ctx, CodexHome(), id)
}

func codex(start *staffing.MemberStart, team string, here Here) staffing.Signal {
	sig := staffing.Signal{Args: codexDefaults(start.Cwd, start.Args)}
	for i, a := range start.Args {
		if strings.HasPrefix(a, "notify=") || (a == "-c" && i+1 < len(start.Args) && strings.HasPrefix(start.Args[i+1], "notify=")) {
			sig.Skipped = SkippedArgs
			return sig
		}
	}
	sig.Wired = true
	sig.Args = append(sig.Args, "-c", "notify="+jsonText([]string{here.Bin, "turn-done", team, start.Short.String()}))
	if then, ok := CodexNotify(CodexHome()); ok {
		sig.Env = map[string]string{EnvNotifyThen: jsonText(then)}
	}
	return sig
}

// notifyLine is Codex's notify setting as config.toml writes it: an array of
// basic strings, which is also JSON.
var notifyLine = regexp.MustCompile(`(?m)^\s*notify\s*=\s*(\[[^\]]*\])`)

// CodexNotify is the notify command the person's Codex config.toml sets, if any
// that hergy can read (an array of double-quoted strings). It reads the file
// and writes nothing.
func CodexNotify(codexHome string) ([]string, bool) {
	if codexHome == "" {
		return nil, false
	}
	raw, err := os.ReadFile(filepath.Join(codexHome, "config.toml"))
	if err != nil {
		return nil, false
	}
	m := notifyLine.FindSubmatch(raw)
	if m == nil {
		return nil, false
	}
	var then []string
	if err := json.Unmarshal(m[1], &then); err != nil || len(then) == 0 {
		return nil, false
	}
	return then, true
}

// CodexHome is the person's Codex directory: CODEX_HOME, else ~/.codex.
func CodexHome() string {
	if dir := os.Getenv("CODEX_HOME"); dir != "" {
		return dir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".codex")
}

// isCodexTitleTurn tells Codex's title turn by its input, or by a reply that is
// nothing but a title object.
func isCodexTitleTurn(inputs []string, reply string) bool {
	if len(inputs) == 1 && strings.HasPrefix(inputs[0], codexTitleTask) {
		return true
	}
	var title struct {
		Title *string `json:"title"`
	}
	trimmed := strings.TrimSpace(reply)
	return strings.HasPrefix(trimmed, "{") && json.Unmarshal([]byte(trimmed), &title) == nil && title.Title != nil && !strings.Contains(trimmed, "\n")
}

// NotifyThen runs the person's own Codex notify (EnvNotifyThen, as Wire set
// it) with the same JSON argument, and does not wait for it: hergy replaced it
// for that process only (d-a70c). An empty or unreadable value runs nothing.
func NotifyThen(then, payload string) {
	var words []string
	if then == "" || json.Unmarshal([]byte(then), &words) != nil || len(words) == 0 {
		return
	}
	cmd := exec.Command(words[0], append(words[1:], payload)...) //nolint:gosec // G204: the person's own notify, from their config.toml
	cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
	if err := cmd.Start(); err == nil {
		go func() { _ = cmd.Wait() }()
	}
}

// codexTitleTask opens the input of Codex's title turn.
const codexTitleTask = "Generate a concise, single-line task title"

func matchCodexHook(fields hookFields) hookMatch {
	if fields.text("type") == "agent-turn-complete" {
		return nativeEvent
	}
	return noHookMatch
}

func decodeCodexHook(_ context.Context, fields hookFields) (string, string, error) {
	id := fields.text("thread-id")
	if !transcript.IsUUID(id) {
		id = ""
	}
	if matchCodexHook(fields) == noHookMatch {
		return fields.text("last_assistant_message"), id, nil
	}
	reply := fields.text("last-assistant-message")
	if isCodexTitleTurn(hookValue[[]string](fields, "input-messages"), reply) {
		return "", "", ErrNotATurn
	}
	return reply, id, nil
}

func afterCodexTurn(saved SavedTurn) {
	if saved.Recorded {
		reportRexCodexResume(saved.StateDir, saved.Attempt, saved.SessionID, os.Getppid(), saved.At, writeRexResumeFrame)
	}
	NotifyThen(os.Getenv(EnvNotifyThen), saved.Argument)
}

func planCodex(in Invocation) (Program, error) {
	delete(in.Env, EnvRexResumeToken)
	dir, err := screenlog.DefaultDir()
	if err != nil {
		return directProgram(in), nil
	}
	return Program{Command: codexRexCommand(Here{Bin: launcherExecutable(), StateDir: dir}, in)}, nil
}

const codexUpdateSetting = "check_for_update_on_startup"

func codexDefaults(cwd string, profile []string) []string {
	var directory, update bool
	for i, arg := range profile {
		if arg == "--" {
			break
		}
		directory = directory || arg == "-C" || arg == "--cd" ||
			strings.HasPrefix(arg, "-C") || strings.HasPrefix(arg, "--cd=")
		key, _, ok := strings.Cut(codexConfigArg(profile, i), "=")
		update = update || (ok && strings.Trim(strings.TrimSpace(key), `"'`) == codexUpdateSetting)
	}
	var args []string
	if !directory && cwd != "" {
		args = append(args, "-C", cwd)
	}
	if !update {
		args = append(args, "-c", codexUpdateSetting+"=false")
	}
	return args
}

func codexConfigArg(args []string, i int) string {
	arg := args[i]
	if arg == "-c" || arg == "--config" {
		if i+1 < len(args) {
			return args[i+1]
		}
		return ""
	}
	if value, ok := strings.CutPrefix(arg, "--config="); ok {
		return value
	}
	if value, ok := strings.CutPrefix(arg, "-c"); ok {
		return strings.TrimPrefix(value, "=")
	}
	return ""
}

// RexCodexLauncher is the internal process entry point before Codex takes the PTY.
const RexCodexLauncher = "__rex-codex"

// RexCodexProgram wraps the member's Codex command. The notify retains its
// run identity even when Rex restores the program into a new environment.
func RexCodexProgram(bin, stateDir, generation, attempt string, start *staffing.MemberStart) []string {
	member := *start
	member.Signal.Args = slices.Clone(start.Signal.Args)
	for i, arg := range member.Signal.Args {
		if notify, ok := strings.CutPrefix(arg, "notify="); ok {
			var hook []string
			if json.Unmarshal([]byte(notify), &hook) == nil && len(hook) > 0 {
				env := rexTurnEnv(stateDir, generation, attempt)
				member.Signal.Args[i] = "notify=" + jsonText(append(env, hook...))
			}
		}
	}
	return slices.Concat([]string{bin, RexCodexLauncher, stateDir, attempt}, member.StartArgs())
}

func runRexCodex(_ string, stateDir, attempt string, args []string) (int, error) {
	err := execRexMember("codex", stateDir, attempt, args, codexResumeFlags(args))
	if err != nil {
		return 1, err
	}
	return 0, nil
}

func codexResumeFlags(args []string) []string {
	if len(args) >= 2 && args[0] == "resume" {
		return args[2:]
	}
	return args
}

func reportRexCodexResume(stateDir, attempt, id string, pid int, at time.Time, send func([]byte) bool) {
	reportExecResume(stateDir, attempt, []string{"codex", "resume"}, id, pid, at, send)
}

func codexRexCommand(here Here, in Invocation) []string {
	return RexCodexProgram(here.Bin, here.StateDir, in.Generation, in.Attempt, in.Member)
}
