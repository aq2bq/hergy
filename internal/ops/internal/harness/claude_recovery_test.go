package harness

import (
	"os"
	"path/filepath"
	"testing"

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
