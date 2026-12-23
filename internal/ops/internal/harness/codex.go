package harness

import (
	"context"
	"encoding/json"
	"github.com/aq2bq/hergy/internal/ops/internal/screenlog"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/aq2bq/hergy/internal/definition"
	"github.com/aq2bq/hergy/internal/ops/internal/transcript"
)

var codexDriver = Driver{plan: planCodex, forget: ForgetRexCredential, entry: launchEntry{legacy: RexCodexLauncher, run: runRexCodex}, hook: Hook{wire: codex, match: matchCodexHook, decode: decodeCodexHook, after: afterCodexTurn}, transcript: readCodexTranscript, resume: nativeResume{"resume", findCodexSessions}}

func findCodexSessions(ctx context.Context, start definition.Start, ids []string) (map[string]bool, error) {
	dir, err := memberStorage(start, "CODEX_HOME", ".codex", "sessions")
	if err != nil {
		return nil, err
	}
	return searchNativeFiles(ctx, dir, ids, 0, transcript.CodexRolloutMatches)
}

func readCodexTranscript(ctx context.Context, id string) (transcript.Records, error) {
	return transcript.ReadCodex(ctx, CodexHome(), id)
}

func codex(start *definition.Start, team string, here Here) definition.Signal {
	sig := definition.Signal{Args: codexDefaults(start.Cwd, start.Args)}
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
	if saved.Changed {
		ReportRexCodexResume(saved.StateDir, saved.Attempt, saved.SessionID, os.Getppid(), saved.At)
	}
	NotifyThen(os.Getenv(EnvNotifyThen), saved.Argument)
}

func planCodex(in Invocation) (Program, error) {
	delete(in.Env, EnvRexResumeToken)
	dir, err := screenlog.DefaultDir()
	if err != nil {
		return directProgram(in), nil
	}
	return Program{Command: RexCodexProgram(launcherExecutable(), dir, in.Generation, in.Attempt, in.Member)}, nil
}
