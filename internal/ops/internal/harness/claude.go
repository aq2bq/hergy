package harness

import (
	"context"
	"github.com/aq2bq/hergy/internal/ops/internal/transcript"
	"os"
	"path/filepath"
	"strings"

	"github.com/aq2bq/hergy/internal/definition"
)

var claudeDriver = Driver{transcript: readClaudeTranscript, app: "claude-code", ready: claudeReady, resume: nativeResume{"--resume", findClaudeSessions}}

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
