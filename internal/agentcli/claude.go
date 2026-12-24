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
	"github.com/aq2bq/hergy/internal/rexclient"
	"github.com/aq2bq/hergy/internal/rexclient/rexrules"
	"github.com/aq2bq/hergy/internal/statefile"
)

const claudeResumeOption = "--resume"

var claudeDriver = Driver{
	rexResume: nativeRexResume("claude", claudeResumeOption, "", claudeRexRule, claudeRexCommand),
	app:       agentkind.DeclareRexName("claude-code"), ready: claudeReady, plan: planClaude,
	recovery:   LiveRecovery{process: "claude", screen: claudeObserveScreen, history: claudeHistory},
	hook:       Hook{wire: claude, match: matchClaudeHook, decode: decodeClaudeHook},
	transcript: readClaudeTranscript, resume: nativeResume{claudeResumeOption, findClaudeSessions},
}

func claudeRexRule(Here) rexrules.Rule {
	return rexrules.Rule{
		Name: "claude", BuiltIn: true,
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

type claudeSettings struct {
	Hooks map[string][]claudeHookGroup `json:"hooks"`
}

type claudeHookGroup struct {
	Hooks []claudeHook `json:"hooks"`
}

type claudeHook struct {
	Command string `json:"command"`
	Type    string `json:"type"`
}

func claude(start LaunchInput, team string, here Here) Signal {
	if slices.ContainsFunc(start.Args, func(a string) bool { return a == "--settings" || strings.HasPrefix(a, "--settings=") }) {
		return Signal{Skipped: SkippedArgs}
	}
	command := shellWords(here.Bin, "turn-done", team, start.Short)
	settings := claudeSettings{Hooks: map[string][]claudeHookGroup{
		"Stop": {{Hooks: []claudeHook{{Command: command, Type: "command"}}}},
	}}
	return Signal{Wired: true, Args: []string{"--settings", jsonText(settings)}}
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
	var settings claudeSettings
	if err := json.Unmarshal([]byte(start.Signal.Args[1]), &settings); err != nil {
		return start.startArgs()
	}
	stop := settings.Hooks["Stop"]
	if len(stop) != 1 || len(stop[0].Hooks) != 1 {
		return start.startArgs()
	}
	hook := &stop[0].Hooks[0]
	hook.Command = shellWords(rexTurnEnv(stateDir, generation, attempt)...) + " " + hook.Command
	member := start
	member.Signal.Args = slices.Clone(start.Signal.Args)
	member.Signal.Args[1] = jsonText(settings)
	return member.startArgs()
}

func planClaude(in Invocation) (Program, error) {
	dir, err := statefile.DefaultDir()
	if err != nil {
		return directProgram(in), nil
	}
	return Program{Command: claudeRexCommand(Here{StateDir: dir}, in)}, nil
}

func claudeRexCommand(here Here, in Invocation) []string {
	return append([]string{in.Member.Kind.String()}, rexClaudeArgs(in.Member, here.StateDir, in.Generation, in.Attempt)...)
}
