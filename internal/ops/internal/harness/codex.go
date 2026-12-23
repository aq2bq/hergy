package harness

import (
	"context"

	"github.com/aq2bq/hergy/internal/definition"
	"github.com/aq2bq/hergy/internal/ops/internal/transcript"
)

var codexDriver = Driver{transcript: readCodexTranscript, resume: nativeResume{"resume", findCodexSessions}}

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
