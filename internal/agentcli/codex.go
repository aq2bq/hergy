package agentcli

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/aq2bq/hergy/internal/agentcli/transcript"
	"github.com/aq2bq/hergy/internal/domain/instructions"
	"github.com/aq2bq/hergy/internal/rexclient/rexrules"
	"github.com/aq2bq/hergy/internal/statefile"
	"github.com/pelletier/go-toml/v2"
)

const codexResumeOption = "resume"

var codexDriver = Driver{
	instructions:      codexInstructions,
	profile:           codexProfile,
	checkConversation: codexConversationExists,
	rexResume:         nativeRexResume("codex", codexResumeOption, RexCodexLauncher, codexRexRule, codexRexCommand),
	plan:              planCodex, forget: ForgetRexCredential, entry: launchEntry{name: RexCodexLauncher, run: runRexCodex},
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

func findCodexSessions(ctx context.Context, start SessionEnvironment, ids []string) (map[string]bool, error) {
	dir, err := sessionStorage(start, "CODEX_HOME", ".codex", "sessions")
	if err != nil {
		return nil, err
	}
	return searchNativeFiles(ctx, dir, ids, 0, transcript.CodexRolloutMatches)
}

// codexConversationExists checks active storage and reports an incomplete search
// as an error. A missing directory is not proof that the thread is absent.
func codexConversationExists(ctx context.Context, id string) (bool, error) {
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

func codex(start LaunchInput, teamInstance string, here Here) Signal {
	sig := Signal{Args: codexDefaults(start.Cwd, start.Args)}
	for i, a := range start.Args {
		if strings.HasPrefix(a, "notify=") || (a == "-c" && i+1 < len(start.Args) && strings.HasPrefix(start.Args[i+1], "notify=")) {
			sig.Skipped = SkippedArgs
			return sig
		}
	}
	sig.Wired = true
	sig.Args = append(sig.Args, "-c", "notify="+jsonText([]string{here.Bin, "turn-done", teamInstance, start.Short}))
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
	return fields.text("last-assistant-message"), id, nil
}

func afterCodexTurn(saved SavedTurn) {
	if saved.Recorded {
		reportRexCodexResume(saved.StateDir, saved.Attempt, saved.SessionID, os.Getppid(), saved.At, writeRexResumeFrame)
	}
	NotifyThen(os.Getenv(EnvNotifyThen), saved.Argument)
}

func planCodex(in Invocation) (Program, error) {
	delete(in.Env, EnvRexResumeToken)
	dir, err := statefile.DefaultDir()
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
func RexCodexProgram(bin, stateDir, generation, attempt string, start LaunchInput) []string {
	member := start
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
	return slices.Concat([]string{bin, RexCodexLauncher, stateDir, attempt}, member.startArgs())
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
		args = args[2:]
	}
	// Rex validates a short report and reconstructs the full command from the
	// process's actual argv. The body can exceed its report size limit.
	for i := 0; i+1 < len(args); i++ {
		if args[i] == "--" {
			break
		}
		if args[i] == "-c" && strings.HasPrefix(args[i+1], codexInstructionKey+"=") {
			return slices.Concat(args[:i], args[i+2:])
		}
	}
	return args
}

func reportRexCodexResume(stateDir, attempt, id string, pid int, at time.Time, send func([]byte) bool) {
	reportExecResume(stateDir, attempt, []string{"codex", "resume"}, id, pid, at, send)
}

func codexRexCommand(here Here, in Invocation) []string {
	return RexCodexProgram(here.Bin, here.StateDir, in.Generation, in.Attempt, in.Member)
}

const (
	codexInstructionKey   = "developer_instructions"
	codexInstructionLimit = 65_536
)

var codexInstructions = systemInstructions{
	via:     "-c " + codexInstructionKey,
	refresh: instructions.Restart,
	unavailable: func(start LaunchInput, body string) string {
		if len(codexInstructionArg(body)) > codexInstructionLimit {
			return "codex_size"
		}
		return codexInstructionConflict(start)
	},
	arguments: func(body string) []string {
		return []string{"-c", codexInstructionArg(body)}
	},
}

func codexInstructionArg(body string) string {
	return codexInstructionKey + "=" + strings.ReplaceAll(jsonText(body), "\x7f", "\\u007f")
}

func codexInstructionConflict(start LaunchInput) string {
	args := start.Args
	var profile, cd string
	for i, arg := range args {
		if arg == "--" {
			break
		}
		key, _, ok := strings.Cut(codexConfigArg(args, i), "=")
		if ok && strings.Trim(strings.TrimSpace(key), `"'`) == codexInstructionKey {
			return "argument_conflict"
		}
		if value, ok := codexLaunchOption(args, i, "-p", "--profile"); ok {
			profile = value
		}
		if value, ok := codexLaunchOption(args, i, "-C", "--cd"); ok {
			cd = value
		}
	}
	home := codexInstructionHome(start)
	if home == "" {
		return "codex_config_unreadable"
	}
	if reason := codexInstructionFile(filepath.Join(home, "config.toml"), "codex_config_conflict"); reason != "" {
		return reason
	}
	if profile != "" && filepath.IsLocal(profile) {
		if reason := codexInstructionFile(filepath.Join(home, profile+".config.toml"), "codex_profile_conflict"); reason != "" {
			return reason
		}
	}
	if !filepath.IsAbs(cd) {
		cd = filepath.Join(start.Cwd, cd)
	}
	return codexProjectInstructionConflict(cd)
}

func codexLaunchOption(args []string, i int, short, long string) (string, bool) {
	arg := args[i]
	if arg == short || arg == long {
		if i+1 < len(args) {
			return args[i+1], true
		}
		return "", false
	}
	if value, ok := strings.CutPrefix(arg, long+"="); ok {
		return value, true
	}
	if value, ok := strings.CutPrefix(arg, short); ok {
		return strings.TrimPrefix(value, "="), true
	}
	return "", false
}

func codexInstructionHome(start LaunchInput) string {
	home, set := start.Env["CODEX_HOME"]
	if home == "" {
		if !set {
			home = os.Getenv("CODEX_HOME")
		}
		if home == "" {
			user := start.Env["HOME"]
			if user == "" {
				user, _ = os.UserHomeDir()
			}
			if user == "" {
				return ""
			}
			home = filepath.Join(user, ".codex")
		}
	}
	if !filepath.IsAbs(home) {
		home = filepath.Join(start.Cwd, home)
	}
	return home
}

func codexInstructionFile(path, conflict string) string {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return ""
	}
	var config map[string]any
	if err != nil || toml.Unmarshal(data, &config) != nil {
		return "codex_config_unreadable"
	}
	if _, exists := config[codexInstructionKey]; exists {
		return conflict
	}
	return ""
}

// Codex can load project settings as soon as the user trusts the workspace.
// Check the files up to the repository root even before trust is confirmed.
func codexProjectInstructionConflict(cwd string) string {
	for dir := cwd; filepath.IsAbs(dir); dir = filepath.Dir(dir) {
		if reason := codexInstructionFile(filepath.Join(dir, ".codex", "config.toml"), "codex_project_conflict"); reason != "" {
			return reason
		}
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil || dir == filepath.Dir(dir) {
			break
		}
	}
	return ""
}
