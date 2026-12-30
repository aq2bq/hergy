package agentcli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/aq2bq/hergy/internal/agentcli/transcript"
	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/domain/instructions"
	"github.com/aq2bq/hergy/internal/rexclient"
	"github.com/aq2bq/hergy/internal/rexclient/rexrules"
	"github.com/aq2bq/hergy/internal/statefile"
)

const claudeResumeOption = "--resume"

var claudeDriver = Driver{
	instructions: claudeInstructions,
	profile:      claudeProfile,
	rexResume:    nativeRexResume("claude", claudeResumeOption, "", claudeRexRule, claudeRexCommand),
	app:          agentkind.DeclareRexName("claude-code"), ready: claudeReady, plan: planClaude,
	forget:     forgetClaude,
	recovery:   LiveRecovery{process: "claude", screen: claudeObserveScreen, history: claudeHistory},
	hook:       Hook{wire: claude, match: matchClaudeHook, decode: decodeClaudeHook},
	transcript: readClaudeTranscript, resume: nativeResume{claudeResumeOption, findClaudeSessions},
}

func claudeRexRule(Here) rexrules.Rule {
	return rexrules.Rule{
		Name: "claude", BuiltIn: true, Extend: true,
		Flags:   rexrules.Keep(claudeAppendInstructionFile, ""),
		Command: []rexrules.Word{rexrules.Literal("claude"), rexrules.Literal(claudeResumeOption), rexrules.UUID()},
	}
}

func claudeReady(state rexclient.Status, capture func() (string, error)) (rexclient.Status, error) {
	if state != rexclient.StatusAbsent {
		return state, nil
	}
	screen, err := capture()
	if err != nil {
		return rexclient.StatusAbsent, err
	}
	if claudeQuestion(screen, claudeStartupQuestion) {
		return rexclient.StatusBlocked, nil
	}
	return rexclient.StatusAbsent, nil
}

func findClaudeSessions(ctx context.Context, start SessionEnvironment, ids []string) (map[string]bool, error) {
	dir, err := sessionStorage(start, "CLAUDE_CONFIG_DIR", ".claude", "projects")
	if err != nil {
		return nil, err
	}
	return searchNativeFiles(ctx, dir, ids, 1, func(filename, id string) bool { return filename == id+".jsonl" })
}

func readClaudeTranscript(ctx context.Context, id string) (transcript.Records, error) {
	home, _ := os.UserHomeDir()
	root := os.Getenv("CLAUDE_CONFIG_DIR")
	if root == "" && home != "" {
		root = filepath.Join(home, ".claude")
	}
	return transcript.ReadClaude(ctx, root, id)
}

type claudeHookGroup struct {
	Hooks []claudeHook `json:"hooks"`
}

type claudeHook struct {
	Command string `json:"command"`
	Type    string `json:"type"`
}

func claude(start LaunchInput, teamInstance string, here Here) Signal {
	index, size, raw := claudeSettingsArg(start.Args)
	if size > 0 {
		if _, nextSize, _ := claudeSettingsArg(start.Args[index+size:]); nextSize > 0 {
			return Signal{Skipped: SkippedArgs}
		}
	}
	if size > 0 && !strings.HasPrefix(strings.TrimSpace(raw), "{") {
		return Signal{Skipped: SkippedArgs}
	}
	if size == 0 && slices.ContainsFunc(start.Args, func(a string) bool {
		return a == claudeSettingsOption || strings.HasPrefix(a, claudeSettingsOption+"=")
	}) {
		return Signal{Skipped: SkippedArgs}
	}
	config, err := readModelObject(raw)
	if err != nil {
		return Signal{Skipped: SkippedArgs}
	}
	hooks, stop, err := claudeStopHooks(config)
	if err != nil {
		return Signal{Skipped: SkippedArgs}
	}
	command := shellWords(here.Bin, "turn-done", teamInstance, start.Short)
	stop = append(stop, jsonValue(claudeHookGroup{Hooks: []claudeHook{{Command: command, Type: "command"}}}))
	hooks["Stop"] = jsonValue(stop)
	config["hooks"] = jsonValue(hooks)
	return Signal{Wired: true, Args: []string{claudeSettingsOption, jsonText(config)}}
}

func matchClaudeHook(fields hookFields) hookMatch {
	if fields.text("hook_event_name") == "Stop" {
		return implicitHook
	}
	return noHookMatch
}

func decodeClaudeHook(_ context.Context, fields hookFields) (string, string, error) {
	id := fields.text("session_id")
	if !transcript.IsUUID(id) {
		id = ""
	}
	return fields.text("last_assistant_message"), id, nil
}

// rexClaudeArgs embeds the run identity in hergy's generated Stop command.
func rexClaudeArgs(start LaunchInput, stateDir, generation, attempt string) []string {
	if !start.Signal.Wired || len(start.Signal.Args) != 2 {
		return start.startArgs()
	}
	config, err := readModelObject(start.Signal.Args[1])
	if err != nil {
		return start.startArgs()
	}
	hooks, stop, err := claudeStopHooks(config)
	if err != nil || len(stop) == 0 {
		return start.startArgs()
	}
	var added claudeHookGroup
	if err := json.Unmarshal(stop[len(stop)-1], &added); err != nil || len(added.Hooks) != 1 {
		return start.startArgs()
	}
	if stateDir != "" {
		hook := &added.Hooks[0]
		hook.Command = shellWords(rexTurnEnv(stateDir, generation, attempt)...) + " " + hook.Command
	}
	stop[len(stop)-1] = jsonValue(added)
	hooks["Stop"] = jsonValue(stop)
	config["hooks"] = jsonValue(hooks)
	settings := []string{claudeSettingsOption, jsonText(config)}
	if index, size, _ := claudeSettingsArg(start.Args); size > 0 {
		return slices.Concat(start.ResumeArgs, start.Args[:index], settings, start.Args[index+size:])
	}
	return slices.Concat(start.ResumeArgs, start.Args, settings)
}

func planClaude(in Invocation) (Program, error) {
	dir, _ := statefile.DefaultDir()
	program := Program{Command: claudeRexCommand(Here{StateDir: dir}, in)}
	if in.Member.Instructions != nil && in.Member.Instructions.Method == instructions.File {
		if err := makeRexAttemptDir(claudeAttemptDir(dir, in.Attempt)); err != nil {
			return Program{}, err
		}
		program.Discard = func() error { return forgetClaude(dir, in.Attempt) }
	}
	return program, nil
}

func claudeAttemptDir(dir, attempt string) string {
	return filepath.Join(dir, "rex-claude", strings.TrimSuffix(credentialName(attempt), ".json"))
}

func forgetClaude(dir, attempt string) error {
	if attempt == "" {
		return nil
	}
	return forgetRexAttemptDir(claudeAttemptDir(dir, attempt))
}

func claudeRexCommand(here Here, in Invocation) []string {
	return append([]string{in.Member.Kind.String()}, rexClaudeArgs(in.Member, here.StateDir, in.Generation, in.Attempt)...)
}

const claudeAppendInstructions = "--append-system-prompt"
const claudeAppendInstructionFile = "--append-system-prompt-file"

var claudeInstructions = systemInstructions{
	via:     claudeAppendInstructionFile,
	refresh: instructions.Restart,
	target: func(dir, attempt string) instructionFile {
		return instructionFile{dir: claudeAttemptDir(dir, attempt), path: "instructions.md"}
	},
	useFile: func(in *Invocation, path string) {
		in.Member.Args = slices.Concat([]string{claudeAppendInstructionFile, path}, in.Member.Args)
	},
	unavailable: func(start LaunchInput, _ string) string {
		for _, arg := range start.Args {
			if arg == "--" {
				break
			}
			flag, _, _ := strings.Cut(arg, "=")
			switch flag {
			case claudeAppendInstructions, claudeAppendInstructionFile:
				return "argument_conflict"
			}
		}
		return ""
	},
}
