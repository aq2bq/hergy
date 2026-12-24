package harness

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/aq2bq/hergy/internal/staffing"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/ops/internal/rexrules"
	"github.com/aq2bq/hergy/internal/ops/internal/screenlog"
	"github.com/aq2bq/hergy/internal/ops/internal/transcript"
)

const claudeResumeOption = "--resume"

var claudeDriver = Driver{
	rexResume: nativeRexResume("claude", claudeResumeOption, "", claudeRexRule, claudeRexCommand),
	app:       agentkind.DeclareRexName("claude-code"), ready: claudeReady, plan: planClaude,
	recovery:   LiveRecovery{process: "claude", screen: claudeScreenState, history: claudeHistory},
	hook:       Hook{wire: claude, match: matchClaudeHook, decode: decodeClaudeHook},
	transcript: readClaudeTranscript, resume: nativeResume{claudeResumeOption, findClaudeSessions},
}

func claudeRexRule(Here) rexrules.Rule {
	return rexrules.Rule{
		Name: "claude", BuiltIn: true,
		Command: []rexrules.Word{rexrules.Literal("claude"), rexrules.Literal(claudeResumeOption), rexrules.UUID()},
	}
}

func claudeReady(state string, capture func() (string, error)) (string, error) {
	if state != "" {
		return state, nil
	}
	screen, err := capture()
	if err != nil {
		return "", err
	}
	if claudeQuestion(screen, claudeStartupQuestion) {
		return "blocked", nil
	}
	return "", nil
}

func findClaudeSessions(ctx context.Context, start staffing.MemberStart, ids []string) (map[string]bool, error) {
	dir, err := memberStorage(start, "CLAUDE_CONFIG_DIR", ".claude", "projects")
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

func claude(start *staffing.MemberStart, team string, here Here) staffing.Signal {
	if slices.ContainsFunc(start.Args, func(a string) bool { return a == "--settings" || strings.HasPrefix(a, "--settings=") }) {
		return staffing.Signal{Skipped: SkippedArgs}
	}
	command := shellWords(here.Bin, "turn-done", team, start.Short.String())
	settings := claudeSettings{Hooks: map[string][]claudeHookGroup{
		"Stop": {{Hooks: []claudeHook{{Command: command, Type: "command"}}}},
	}}
	return staffing.Signal{Wired: true, Args: []string{"--settings", jsonText(settings)}}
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
func rexClaudeArgs(start *staffing.MemberStart, stateDir, generation, attempt string) []string {
	if !start.Signal.Wired || len(start.Signal.Args) != 2 {
		return start.StartArgs()
	}
	var settings claudeSettings
	if err := json.Unmarshal([]byte(start.Signal.Args[1]), &settings); err != nil {
		return start.StartArgs()
	}
	stop := settings.Hooks["Stop"]
	if len(stop) != 1 || len(stop[0].Hooks) != 1 {
		return start.StartArgs()
	}
	hook := &stop[0].Hooks[0]
	hook.Command = shellWords(rexTurnEnv(stateDir, generation, attempt)...) + " " + hook.Command
	member := *start
	member.Signal.Args = slices.Clone(start.Signal.Args)
	member.Signal.Args[1] = jsonText(settings)
	return member.StartArgs()
}

func planClaude(in Invocation) (Program, error) {
	dir, err := screenlog.DefaultDir()
	if err != nil {
		return directProgram(in), nil
	}
	return Program{Command: claudeRexCommand(Here{StateDir: dir}, in)}, nil
}

func claudeRexCommand(here Here, in Invocation) []string {
	return append([]string{in.Member.Kind.String()}, rexClaudeArgs(in.Member, here.StateDir, in.Generation, in.Attempt)...)
}
