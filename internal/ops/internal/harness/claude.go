package harness

import (
	"context"
	"github.com/aq2bq/hergy/internal/ops/internal/transcript"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/aq2bq/hergy/internal/definition"
)

var claudeDriver = Driver{hook: Hook{wire: claude, match: matchClaudeHook, decode: decodeClaudeHook}, transcript: readClaudeTranscript, app: "claude-code", ready: claudeReady, resume: nativeResume{"--resume", findClaudeSessions}}

func claudeReady(state string, capture func() (string, error)) (string, error) {
	if state != "" {
		return state, nil
	}
	screen, err := capture()
	if err != nil {
		return "", err
	}
	if strings.Contains(screen, "Allow external CLAUDE.md file imports?") ||
		strings.Contains(screen, "Yes, I trust this folder and its repository") {
		return "blocked", nil
	}
	return "", nil
}

func findClaudeSessions(ctx context.Context, start definition.Start, ids []string) (map[string]bool, error) {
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

func claude(start *definition.Start, team string, here Here) definition.Signal {
	if slices.ContainsFunc(start.Args, func(a string) bool { return a == "--settings" || strings.HasPrefix(a, "--settings=") }) {
		return definition.Signal{Skipped: SkippedArgs}
	}
	command := shellWords(here.Bin, "turn-done", team, start.Short.String())
	settings := claudeSettings{Hooks: map[string][]claudeHookGroup{
		"Stop": {{Hooks: []claudeHook{{Command: command, Type: "command"}}}},
	}}
	return definition.Signal{Wired: true, Args: []string{"--settings", jsonText(settings)}}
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
