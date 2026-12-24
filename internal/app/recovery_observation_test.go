package app

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/recovery"
	recoveryrex "github.com/aq2bq/hergy/internal/recovery/rexadapter"
	"github.com/aq2bq/hergy/internal/rexclient"
	"github.com/aq2bq/hergy/internal/staffing"
)

func TestRecoveryObservesCapturedScreensByPresenceAndTurnHistory(t *testing.T) {
	pid, tty := recoveryTestTTY(t)
	quietAt := time.Now().Add(-time.Minute).Truncate(time.Second)
	if err := os.Chtimes(tty, quietAt, quietAt); err != nil {
		t.Fatal(err)
	}

	const session = "8e6ce030-e02e-404c-bc53-dcea3def54e7"
	project := t.TempDir()
	config := t.TempDir()
	history := filepath.Join(config, "projects", "project")
	if err := os.MkdirAll(history, 0700); err != nil {
		t.Fatal(err)
	}
	start := staffing.MemberStart{Kind: agentkind.FromProfile("claude"), Cwd: project,
		Env: map[string]string{"CLAUDE_CONFIG_DIR": config}}
	shell := rexclient.ProcessIdentity{PID: pid, Name: "sh", Path: "/bin/sh"}
	live := rexclient.ProcessIdentity{PID: pid, Name: "claude", Cwd: project}
	processes := []struct {
		name     string
		process  rexclient.Process
		presence recovery.Presence
		calls    []string
	}{
		{"unavailable", rexclient.Process{}, recovery.Unavailable, []string{"process"}},
		{"exited", rexclient.Process{LastExit: &struct {
			Code int `json:"exit_code"`
		}{}}, recovery.Exited, []string{"process"}},
		{"shell", rexclient.Process{Child: shell, Foreground: shell}, recovery.Shell, []string{"process", "process", "capture"}},
		{"live", rexclient.Process{Foreground: live}, recovery.Live, []string{"process", "program_status", "capture"}},
	}
	screens := map[string]struct {
		before, after recovery.Reason
		history       bool
	}{
		"background-40.vt": {recovery.Resting, recovery.CannotTellIdle, true},
		"background-60.vt": {recovery.Resting, recovery.BackgroundTask, true},
		"background.vt":    {recovery.Resting, recovery.BackgroundTask, true},
		"draft.vt":         {recovery.UnsentText, recovery.UnsentText, false},
		"resting.vt":       {recovery.Resting, recovery.Resting, true},
		"suggestion.vt":    {recovery.Resting, recovery.Resting, true},
		"turn-40.vt":       {recovery.Resting, recovery.TurnRunning, true},
		"turn-60.vt":       {recovery.Resting, recovery.TurnRunning, true},
		"turn.vt":          {recovery.Resting, recovery.TurnRunning, true},
	}
	dir := filepath.Join("..", "agentcli", "testdata", "recovery")
	fixtures, err := filepath.Glob(filepath.Join(dir, "*.vt"))
	if err != nil || len(fixtures) != len(screens) {
		t.Fatalf("fixtures = %v, %v; expectations = %v", fixtures, err, screens)
	}
	for _, file := range fixtures {
		screen := readFile(t, file)
		expected, ok := screens[filepath.Base(file)]
		if !ok {
			t.Fatalf("missing expectation for %s", file)
		}
		for _, hadTurn := range []bool{false, true} {
			stamp := "2000-01-01T00:00:00Z"
			if hadTurn {
				stamp = time.Now().Add(time.Minute).UTC().Format(time.RFC3339)
			}
			writeFile(t, filepath.Join(history, session+".jsonl"), fmt.Sprintf(
				"{\"type\":\"user\",\"sessionId\":%q,\"timestamp\":%q,\"message\":{\"content\":\"turn\"}}\n", session, stamp))
			for _, process := range processes {
				t.Run(fmt.Sprintf("%s/had-turn=%t/%s", filepath.Base(file), hadTurn, process.name), func(t *testing.T) {
					var calls []string
					read := func(method string, out any) error {
						calls = append(calls, method)
						if method == "process" {
							*out.(*rexclient.Process) = process.process
						}
						return nil
					}
					capture := func() (string, error) {
						calls = append(calls, "capture")
						return screen, nil
					}

					const pane = staffing.PaneRef("pane")
					wantState := recovery.NoClassifier
					wantStarted := false
					wantInput := process.presence == recovery.Shell
					var got recovery.PaneObservation
					var err error
					if process.presence == recovery.Live {
						var reader recoveryrex.LiveReader
						got, err = reader.ReadLivePane(t.Context(), pane, start, session, read, capture)
						wantState = expected.before
						if hadTurn {
							wantState = expected.after
						}
						wantStarted = expected.history
						wantInput = wantState == recovery.Resting
					} else {
						got, err = recoveryrex.ReadPane(t.Context(), pane, read, capture)
					}
					if err != nil || got.Pane != pane || got.Presence != process.presence || got.State != wantState {
						t.Fatalf("observation = %+v, %v; want pane %q, presence %v, state %q", got, err, pane, process.presence, wantState)
					}
					if !slices.Equal(calls, process.calls) {
						t.Fatalf("Rex reads = %v, want %v", calls, process.calls)
					}
					if !got.Started.IsZero() != wantStarted || !got.LastInput.IsZero() != wantInput {
						t.Fatalf("started = %v, last input = %v; want reads %t and %t", got.Started, got.LastInput, wantStarted, wantInput)
					}
				})
			}
		}
	}
}
