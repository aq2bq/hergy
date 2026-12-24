package rexdriver

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/rexclient"
	"github.com/aq2bq/hergy/internal/rexclient/rexid"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
)

func TestCleanupRereadsTheOldPaneBeforeClosing(t *testing.T) {
	for _, tc := range []struct {
		name      string
		finalExit int
		close     bool
	}{
		{name: "same exit settles the replacement", close: true},
		{name: "different exit leaves the replacement pending", finalExit: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, observed, old, next := cleanupTeam(t)
			reads := 0
			r.query = func(_ context.Context, method string, in, out any) error {
				switch method {
				case "session.view":
					return cleanupView(old, next, out)
				case rexclient.TerminalMethod + "process":
					if got := in.(map[string]any)["block_id"]; got != old.BlockID {
						t.Fatalf("Rex read pane %q, want old pane %q", got, old.BlockID)
					}
					reads++
					exit := 0
					if reads == 2 {
						exit = tc.finalExit
					}
					return json.Unmarshal(fmt.Appendf(nil, `{"last_exit":{"exit_code":%d}}`, exit), out)
				default:
					t.Fatalf("unexpected Rex request %q", method)
					return nil
				}
			}
			writes := 0
			r.run = func(_ context.Context, body []byte, args ...string) ([]byte, error) {
				writes++
				if len(args) <= 4 || args[4] != "block.close" || string(body) != fmt.Sprintf(`{"block_id":%q}`, old.BlockID) {
					t.Fatalf("unexpected Rex write: %q, %s", args, body)
				}
				return nil, nil
			}
			result, retryAt := r.AdvancePendingCleanups(t.Context(), observed)
			if !retryAt.IsZero() {
				t.Fatalf("exit observation scheduled a quiet-input recheck at %v", retryAt)
			}
			got, err := r.current()
			if err != nil {
				t.Fatal(err)
			}
			pending := got.Staffing().PendingCleanups()
			active, _ := got.RexAttempt(old.Label)
			if reads != 2 || (len(result) == 1) != tc.close || (writes == 1) != tc.close ||
				(len(pending) == 0) != tc.close || active.ID != next.ID || active.BlockID != next.BlockID {
				t.Fatalf("reads=%d writes=%d result=%+v pending=%+v current=%+v", reads, writes, result, pending, active)
			}
		})
	}
}

func TestPendingOldPaneTerminalEventsWakeTheRexTurnFeed(t *testing.T) {
	key := rexBlockKey{session: feedSession, block: feedBlock}
	next := make(chan struct{})
	f := rexFeed{next: next, cleanupBlocks: map[rexBlockKey]bool{key: true}}
	f.apply(rexclient.Event{Kind: rexclient.TerminalChanged, Session: key.session, Block: "another-block"})
	select {
	case <-next:
		t.Fatal("an unrelated pane woke the turn feed")
	default:
	}
	f.apply(rexclient.Event{Kind: rexclient.TerminalChanged, Session: key.session, Block: key.block})
	select {
	case <-next:
	default:
		t.Fatal("an event for the pending old pane did not wake the turn feed")
	}
}

func cleanupTeam(t *testing.T) (*Rex, staffingfile.Reading, staffingfile.RexAttempt, staffingfile.RexAttempt) {
	t.Helper()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	r := feedTeam(t)
	observed, err := r.current()
	if err != nil {
		t.Fatal(err)
	}
	old, ok := observed.RexAttempt("demo-lead")
	if !ok {
		t.Fatal("fixture has no old pane")
	}
	next, err := r.store.ReplaceRexAttempt(r.team, r.generation, old, old.Kind)
	if err != nil {
		t.Fatal(err)
	}
	window, err := rexid.ParseWindow(old.WindowID)
	if err != nil {
		t.Fatal(err)
	}
	block, err := rexid.ParseBlock("block:01a27827-3a33-7c5c-b1d2-efc82d98023d")
	if err != nil {
		t.Fatal(err)
	}
	if err := r.store.PlaceRexAttempt(r.team, r.generation, next, window, block); err != nil {
		t.Fatal(err)
	}
	next.BlockID = block.String()
	if _, err := r.store.ReplacementClosed(r.team, r.generation, next, false); err != nil {
		t.Fatal(err)
	}
	observed, err = r.current()
	if err != nil {
		t.Fatal(err)
	}
	return r, observed, old, next
}

func cleanupView(old, next staffingfile.RexAttempt, out any) error {
	return json.Unmarshal(fmt.Appendf(nil,
		`{"session_id":%q,"windows":[{"window_id":%q,"layers":[{"blocks":[{"block_id":%q,"label":"demo-lead"},{"block_id":%q,"label":"demo-lead"}]}]}]}`,
		feedSession, feedWindow, old.BlockID, next.BlockID), out)
}

func TestCleanupUsesLastInputOfTheOldForeground(t *testing.T) {
	for _, terminal := range []bool{true, false} {
		label := "without a TTY"
		if terminal {
			label = "with a TTY"
		}
		t.Run(label, func(t *testing.T) {
			pid, tty := cleanupProcess(t, terminal)
			r, observed, old, next := cleanupTeam(t)
			status := "idle"
			r.query = func(_ context.Context, method string, in, out any) error {
				switch method {
				case "session.view":
					return cleanupView(old, next, out)
				case rexclient.TerminalMethod + "process", rexclient.TerminalMethod + "program_status":
					if got := in.(map[string]any)["block_id"]; got != old.BlockID {
						t.Fatalf("Rex read pane %q, want old pane %q", got, old.BlockID)
					}
					if method == rexclient.TerminalMethod+"process" {
						return json.Unmarshal(fmt.Appendf(nil, `{"foreground":{"pid":%d,"name":"codex"}}`, pid), out)
					}
					return json.Unmarshal(fmt.Appendf(nil, `{"records":[{"app":"codex","owner":{"pid":%d,"name":"codex"},"state":%q}]}`, pid, status), out)
				default:
					t.Fatalf("unexpected Rex request %q", method)
					return nil
				}
			}
			writes := 0
			r.run = func(_ context.Context, body []byte, args ...string) ([]byte, error) {
				writes++
				if len(args) <= 4 || args[4] != "block.close" || string(body) != fmt.Sprintf(`{"block_id":%q}`, old.BlockID) {
					t.Fatalf("unexpected Rex write: %q, %s", args, body)
				}
				return nil, nil
			}
			if !terminal {
				if _, err := rexclient.LocalProcessStarted(t.Context(), pid); err != nil {
					t.Fatalf("process must still exist for the missing TTY case: %v", err)
				}
				if notices, retryAt := r.AdvancePendingCleanups(t.Context(), observed); writes != 0 || len(notices) != 0 || !retryAt.IsZero() {
					t.Fatalf("missing TTY authorized close or retry: writes=%d notices=%+v retry=%v", writes, notices, retryAt)
				}
				pending, err := r.current()
				if err != nil || len(pending.Staffing().PendingCleanups()) != 1 {
					t.Fatalf("missing TTY lost the pending cleanup: %v", err)
				}
				return
			}
			input := time.Now().UTC().Truncate(time.Second).Add(-10 * time.Second)
			if err := os.Chtimes(tty, input, input); err != nil {
				t.Fatal(err)
			}
			if notices, retryAt := r.AdvancePendingCleanups(t.Context(), observed); writes != 0 || len(notices) != 0 || !retryAt.Equal(input.Add(2*time.Minute)) {
				t.Fatalf("recent input: writes=%d notices=%+v retry=%v, want %v", writes, notices, retryAt, input.Add(2*time.Minute))
			}
			status = "done"
			quiet := input.Add(-5 * time.Minute)
			if err := os.Chtimes(tty, quiet, quiet); err != nil {
				t.Fatal(err)
			}
			notices, retryAt := r.AdvancePendingCleanups(t.Context(), observed)
			if writes != 1 || len(notices) != 1 || notices[0].Err != nil || !retryAt.IsZero() {
				t.Fatalf("quiet input: writes=%d notices=%+v retry=%v", writes, notices, retryAt)
			}
		})
	}
}

// cleanupProcess runs a waiting shell with its own PTY or in a session without
// a controlling terminal. Only the PTY created for this test is timestamped.
func cleanupProcess(t *testing.T, terminal bool) (int, string) {
	t.Helper()
	// The helper receives its final line during cleanup, after testing
	// has canceled t.Context.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), 15*time.Second)
	t.Cleanup(cancel)
	const body = `printf 'cleanup-tty %s %s
' "$$" "$(tty)"; IFS= read -r line`
	var cmd *exec.Cmd
	switch {
	case !terminal:
		cmd = exec.CommandContext(ctx, "/bin/sh", "-c", body)
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	case runtime.GOOS == "darwin":
		cmd = exec.CommandContext(ctx, "/usr/bin/script", "-q", "/dev/null", "/bin/sh", "-c", body)
	default:
		cmd = exec.CommandContext(ctx, "/usr/bin/script", "-q", "-c", body, "/dev/null")
		cmd.Env = append(cmd.Environ(), "SHELL=/bin/sh")
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		fmt.Fprintln(stdin, "done")
		if err := cmd.Wait(); err != nil {
			t.Errorf("terminal fixture: %v", err)
		}
	})
	lines := bufio.NewScanner(stdout)
	if !lines.Scan() {
		t.Fatalf("terminal fixture did not announce its process: %v", lines.Err())
	}
	parts := strings.Fields(lines.Text())
	if len(parts) < 3 || parts[0] != "cleanup-tty" {
		t.Fatalf("unexpected terminal fixture line %q", lines.Text())
	}
	pid, err := strconv.Atoi(parts[1])
	if err != nil || pid <= 0 {
		t.Fatalf("invalid fixture process ID %q", parts[1])
	}
	if terminal && (!strings.HasPrefix(parts[2], "/dev/") || parts[2] == "/dev/tty") {
		t.Fatalf("terminal fixture has no private terminal: %q", parts[2])
	}
	return pid, parts[2]
}
