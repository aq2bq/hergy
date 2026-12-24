package rexadapter

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/agentcli"
	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/recovery"
	"github.com/aq2bq/hergy/internal/rexclient"
)

func screenReason(screen agentcli.ScreenObservation, hadTurn bool) recovery.Reason {
	reason, _ := screenFacts(screen).AfterTurnHistory(hadTurn)
	return reason
}

func TestClaudeRecoveryClassifiesCapturedScreens(t *testing.T) {
	driver := agentcli.Lookup(agentkind.FromProfile("claude")).LiveRecovery()
	for _, tc := range []struct {
		name    string
		hadTurn bool
		want    recovery.Reason
	}{
		{"resting", false, recovery.Resting},
		{"suggestion", true, recovery.Resting},
		{"draft", false, recovery.UnsentText},
		{"turn", true, recovery.TurnRunning},
		{"background", true, recovery.BackgroundTask},
		{"turn-60", true, recovery.TurnRunning},
		{"turn-40", true, recovery.TurnRunning},
		{"background-60", true, recovery.BackgroundTask},
		{"background-40", true, recovery.CannotTellIdle},
		{"background-40", false, recovery.Resting},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join("..", "..", "agentcli", "testdata", "recovery", tc.name+".vt"))
			if err != nil {
				t.Fatal(err)
			}
			if got := screenReason(driver.ObserveScreen(string(raw)), tc.hadTurn); got != tc.want {
				t.Fatalf("state = %s, want %s", got, tc.want)
			}
		})
	}
}

func TestClaudeRecoveryDoesNotTreatAnUnframedPromptAsIdle(t *testing.T) {
	driver := agentcli.Lookup(agentkind.FromProfile("claude")).LiveRecovery()
	for _, screen := range []string{"❯ typed earlier", "unknown screen", "❯\u00a0\x1b[7m "} {
		if got := screenReason(driver.ObserveScreen(screen), false); got != recovery.CannotTellIdle {
			t.Fatalf("state = %s for %q", got, screen)
		}
	}
	if got := screenReason(driver.ObserveScreen("Allow external CLAUDE.md file imports?\nNo\n"), false); got != recovery.Question {
		t.Fatalf("question state = %s", got)
	}
}

func TestClaudeQuestionDetectionContract(t *testing.T) {
	for _, tt := range []struct {
		name, screen string
		ready        rexclient.Status
		live         recovery.Reason
	}{
		{"external imports", "Allow external CLAUDE.md file imports?", rexclient.StatusBlocked, recovery.Question},
		{"full folder trust", "Yes, I trust this folder and its repository", rexclient.StatusBlocked, recovery.Question},
		{"short folder trust", "Yes, I trust this folder", rexclient.StatusAbsent, recovery.Question},
		{"folder title", "Trust this folder?", rexclient.StatusAbsent, recovery.Question},
		{"permission footer", "Press Enter to confirm  ·  Esc to cancel", rexclient.StatusAbsent, recovery.Question},
		{"proceed prompt", "Would you like to proceed?", rexclient.StatusAbsent, recovery.Question},
		{"styled trust", "Yes, I trust this \x1b[1mfolder\x1b[0m and its repository", rexclient.StatusAbsent, recovery.Question},
		{"question in older history", "Allow external CLAUDE.md file imports?\n" + strings.Repeat("history\n", 16), rexclient.StatusBlocked, recovery.CannotTellIdle},
		{"regular screen", "A plain output line", rexclient.StatusAbsent, recovery.CannotTellIdle},
	} {
		t.Run(tt.name, func(t *testing.T) {
			driver := agentcli.Lookup(agentkind.FromProfile("claude"))
			got, err := driver.Ready(rexclient.StatusAbsent, func() (string, error) { return tt.screen, nil })
			if got != tt.ready || err != nil {
				t.Errorf("Ready = %v, %v, want %v", got, err, tt.ready)
			}
			for _, hadTurn := range []bool{false, true} {
				if got := screenReason(driver.LiveRecovery().ObserveScreen(tt.screen), hadTurn); got != tt.live {
					t.Errorf("ScreenState(hadTurn=%t) = %q, want %q", hadTurn, got, tt.live)
				}
			}
		})
	}
}
