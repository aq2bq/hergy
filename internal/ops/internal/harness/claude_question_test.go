package harness

import (
	"errors"
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/ops/internal/recovery"
)

func TestClaudeQuestionDetectionContract(t *testing.T) {
	for _, tt := range []struct {
		name, screen string
		ready        string
		live         recovery.Reason
	}{
		{"external imports", "Allow external CLAUDE.md file imports?", "blocked", recovery.Question},
		{"full folder trust", "Yes, I trust this folder and its repository", "blocked", recovery.Question},
		{"short folder trust", "Yes, I trust this folder", "", recovery.Question},
		{"folder title", "Trust this folder?", "", recovery.Question},
		{"permission footer", "Press Enter to confirm  ·  Esc to cancel", "", recovery.Question},
		{"proceed prompt", "Would you like to proceed?", "", recovery.Question},
		{"styled trust", "Yes, I trust this \x1b[1mfolder\x1b[0m and its repository", "", recovery.Question},
		{"question in older history", "Allow external CLAUDE.md file imports?\n" + strings.Repeat("history\n", 16), "blocked", recovery.Unknown},
		{"regular screen", "A plain output line", "", recovery.Unknown},
	} {
		t.Run(tt.name, func(t *testing.T) {
			driver := Lookup(agentkind.FromProfile("claude"))
			got, err := driver.Ready("", func() (string, error) { return tt.screen, nil })
			if got != tt.ready || err != nil {
				t.Errorf("Ready = %q, %v, want %q", got, err, tt.ready)
			}
			for _, hadTurn := range []bool{false, true} {
				if got := driver.LiveRecovery().ScreenState(tt.screen, hadTurn); got != tt.live {
					t.Errorf("ScreenState(hadTurn=%t) = %q, want %q", hadTurn, got, tt.live)
				}
			}
		})
	}
}

func TestClaudeReadyPrefersReportedState(t *testing.T) {
	driver := Lookup(agentkind.FromProfile("claude"))
	if got, err := driver.Ready("idle", func() (string, error) {
		t.Fatal("capture called with a Rex state")
		return "", nil
	}); got != "idle" || err != nil {
		t.Fatalf("Ready = %q, %v, want idle", got, err)
	}
	wantErr := errors.New("screen unavailable")
	if got, err := driver.Ready("", func() (string, error) { return "", wantErr }); got != "" || !errors.Is(err, wantErr) {
		t.Fatalf("Ready = %q, %v, want capture error", got, err)
	}
}
