package harness

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/definition"
	"github.com/aq2bq/hergy/internal/ops/internal/recovery"
)

func TestClaudeRecoveryClassifiesCapturedScreens(t *testing.T) {
	for _, tc := range []struct {
		name    string
		hadTurn bool
		want    recovery.Reason
	}{
		{"resting", false, recovery.Resting},
		{"suggestion", true, recovery.Resting},
		{"draft", false, recovery.Draft},
		{"turn", true, recovery.Turn},
		{"background", true, recovery.Background},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join("testdata", "recovery", tc.name+".vt"))
			if err != nil {
				t.Fatal(err)
			}
			if got := Lookup("claude").RecoveryState(string(raw), tc.hadTurn); got != tc.want {
				t.Fatalf("state = %s, want %s", got, tc.want)
			}
		})
	}
}

func TestClaudeRecoveryDoesNotTreatAnUnframedPromptAsIdle(t *testing.T) {
	for _, screen := range []string{"❯ typed earlier", "unknown screen", "❯\u00a0\x1b[7m "} {
		if got := Lookup("claude").RecoveryState(screen, false); got != recovery.Unknown {
			t.Fatalf("state = %s for %q", got, screen)
		}
	}
	if got := Lookup("claude").RecoveryState("Allow external CLAUDE.md file imports?\nNo\n", false); got != recovery.Question {
		t.Fatalf("question state = %s", got)
	}
}

func TestClaudeRecoveryCountsOnlyMessagesFromTheCurrentProcess(t *testing.T) {
	const session = "12345678-90ab-cdef-1234-567890abcdef"
	state := t.TempDir()
	path := filepath.Join(state, "projects", "project")
	if err := os.MkdirAll(path, 0700); err != nil {
		t.Fatal(err)
	}
	old := "2026-12-23T10:20:30Z"
	raw := `{"type":"user","sessionId":"` + session + `","timestamp":"` + old + `","message":{"content":"previous turn"}}` + "\n"
	if err := os.WriteFile(filepath.Join(path, session+".jsonl"), []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	start := definition.Start{Env: map[string]string{"CLAUDE_CONFIG_DIR": state}}
	at, _ := time.Parse(time.RFC3339, old)
	if got, err := ClaudeTurnSince(t.Context(), start, session, at.Add(time.Second)); got || err != nil {
		t.Fatalf("earlier turn = %t, %v", got, err)
	}
	if got, err := ClaudeTurnSince(t.Context(), start, session, at); !got || err != nil {
		t.Fatalf("turn at process start = %t, %v", got, err)
	}
}
