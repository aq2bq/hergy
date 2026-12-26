package app

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/app/teststate"
	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/recovery"
	recoveryrex "github.com/aq2bq/hergy/internal/recovery/rexadapter"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter/rexdriver"
)

func TestLiveRecoveryFinalCheckKeepsTheOriginalBlock(t *testing.T) {
	pid, tty := recoveryTestTTY(t)
	otherPID, otherTTY := recoveryTestTTY(t)
	for _, tc := range []struct {
		name     string
		presence recovery.Presence
		change   string
	}{
		{"live PID changed", recovery.Live, "pid"},
		{"live screen state changed", recovery.Live, "question"},
		{"live last input changed", recovery.Live, "input"},
		{"live process exited", recovery.Live, "exit"},
		{"live process moved outside the project", recovery.Live, "cwd"},
		{"live process reported idle", recovery.Live, "status"},
		{"unchanged live", recovery.Live, ""},
		{"unchanged exited", recovery.Exited, ""},
		{"replacement targets the caller", recovery.Exited, "caller"},
		{"unchanged childless shell", recovery.Shell, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const label = "demo-lead"
			const session = "8e6ce030-e02e-404c-bc53-dcea3def54e7"
			const window = "window:01a27827-3a5c-74e5-a45d-90b85942a5e0"
			const block = "block:01a27827-3a33-7c5c-b1d2-efc82d98023c"
			root := teststate.RexLaunch(t)
			t.Setenv("TMPDIR", t.TempDir())
			project := t.TempDir()
			if err := teststate.Write(teststate.Instance{Name: "demo", Template: "demo", Project: project, WorkspaceID: teststate.LaunchSession}); err != nil {
				t.Fatal(err)
			}
			kind := agentkind.FromProfile("claude")
			if err := teststate.PlaceRex("demo", label, kind, window, block); err != nil {
				t.Fatal(err)
			}
			writeFile(t, filepath.Join(root, window), "team:demo")
			writeFile(t, filepath.Join(root, block), label+" "+window+"\n")
			statusPath := filepath.Join(root, block+".status")
			writeFile(t, statusPath, `{"records":[]}`)
			writeFile(t, filepath.Join(root, block+".screen"), readFile(t, filepath.Join("..", "agentcli", "testdata", "recovery", "resting.vt")))
			writeFile(t, filepath.Join(root, "claude", "projects", "project", session+".jsonl"),
				`{"type":"user","sessionId":"`+session+`","timestamp":"2000-01-01T00:00:00Z","message":{"content":"previous turn"}}`+"\n")
			processPath := filepath.Join(root, block+".process")
			liveProcess := func(pid int, cwd string) string {
				return fmt.Sprintf(`{"foreground":{"pid":%d,"name":"claude","cwd":%q}}`, pid, cwd)
			}
			const exited = `{"last_exit":{"exit_code":0}}`
			switch tc.presence {
			case recovery.Exited:
				writeFile(t, processPath, exited)
			case recovery.Shell:
				writeFile(t, processPath, fmt.Sprintf(`{"foreground":{"pid":%d,"name":"sh"},"child":{"pid":%d,"path":"/bin/sh"}}`, pid, pid))
			default:
				writeFile(t, processPath, liveProcess(pid, project))
			}
			quietAt := time.Now().Add(-10 * time.Minute).Truncate(time.Second)
			for _, path := range []string{tty, otherTTY} {
				if err := os.Chtimes(path, quietAt, quietAt); err != nil {
					t.Fatal(err)
				}
			}

			state := teamState(t, "demo")
			launch := state.Staffing()
			agent, ok := launch.Agent(label)
			if !ok {
				t.Fatal("missing original registration")
			}
			driver, err := rexdriver.Open(t.Context(), state)
			if err != nil {
				t.Fatal(err)
			}
			reader := recoveryrex.NewPaneReader(driver)
			memberName, _ := name.ParseMemberName("lead")
			full, _ := launch.Name().Member(memberName)
			member := staffing.MemberStart{Kind: kind, Name: full, Short: memberName.Short(), Cwd: project,
				Env:    map[string]string{"CLAUDE_CONFIG_DIR": filepath.Join(root, "claude")},
				Resume: &staffing.Resume{Args: []string{"--resume", session}, SessionKind: "id", SessionValue: session}}
			wireStart(&member, "demo")

			var observed recovery.PaneObservation
			if tc.presence == recovery.Live {
				observed, err = reader.ReadLiveRecoveryPane(name.PaneID(block), member, session)
			} else {
				observed, err = reader.ReadRecoveryPane(name.PaneID(block))
			}
			if err != nil || observed.Presence != tc.presence || tc.presence == recovery.Live && observed.State != recovery.Resting {
				t.Fatalf("initial pane = %+v, %v", observed, err)
			}
			observation := []recovery.Observation{{Agent: agent.Ref, Presence: observed.Presence, On: observed.State,
				PID: observed.PID, LastInput: observed.LastInput, Started: observed.Started}}
			var rec recovery.Record
			now := time.Now()
			rec.Step(launch.Ref(), "before", now, observation)
			rec.Step(launch.Ref(), "after", now, observation)
			claimAt := now.Add(recovery.ShellGrace)
			if tc.presence == recovery.Shell {
				first := rec.Step(launch.Ref(), "after", claimAt, observation)
				if first == nil || rec.MayClaim(first, observed, claimAt) {
					t.Fatal("the first shell sample did not start the quiet check")
				}
				claimAt = claimAt.Add(10 * time.Second)
			}
			claim := rec.Step(launch.Ref(), "after", claimAt, observation)
			check := staffing.CheckConversation(session, staffing.ConversationStored)
			if !rec.MayClaim(claim, observed, claimAt) || !rec.Begin(*claim, claimAt) || !rec.PrepareConversation(*claim, true, check, nil) {
				t.Fatal("could not claim the original pane and conversation")
			}
			rec.RecordRestart(claim.Member(), check.Ref())

			switch tc.change {
			case "caller":
				t.Setenv("REX_BLOCK", block)
			case "pid":
				writeFile(t, processPath, liveProcess(otherPID, project))
			case "question":
				writeFile(t, filepath.Join(root, block+".screen"), "Allow external CLAUDE.md file imports?\nNo\n")
			case "input":
				recent := time.Now()
				if err := os.Chtimes(tty, recent, recent); err != nil {
					t.Fatal(err)
				}
			case "exit":
				writeFile(t, processPath, exited)
			case "cwd":
				writeFile(t, processPath, liveProcess(pid, t.TempDir()))
			case "status":
				writeFile(t, statusPath, fmt.Sprintf(`{"records":[{"state":"idle","owner":{"pid":%d,"name":"claude"}}]}`, pid))
			}

			approval := rec.PrepareReplacement(*claim, observed, check, agent.Conversation.Active())
			pane, result, err := reader.ReplaceRecoveryPane(observed, &member, false, approval)
			current := teamState(t, "demo").Staffing()
			calls, readErr := os.ReadFile(filepath.Join(root, "calls"))
			if tc.change != "" {
				want := recovery.ErrPaneChanged
				if tc.change == "caller" {
					want = staffing.ErrReplacementOwnPane
				}
				if pane != "" || result.Valid() || !errors.Is(err, want) {
					t.Fatalf("changed pane was replaced: pane=%v, result=%+v, error=%v", pane, result, err)
				}
				effects := withoutRecoveryCaptures(string(calls))
				if readErr != nil && !os.IsNotExist(readErr) || effects != "" {
					t.Fatalf("changed pane triggered a Rex effect: %s, %v", calls, readErr)
				}
				if _, ok := current.CurrentAgent(agent.Ref); !ok {
					t.Fatal("original registration was not restored")
				}
				if _, err := os.Stat(filepath.Join(root, block)); err != nil {
					t.Fatalf("original pane was not kept: %v", err)
				}
				return
			}
			if err != nil || pane == "" || pane.String() == block || !result.Valid() || !rec.AcceptReplacement(*claim, result) {
				t.Fatalf("unchanged pane did not get a replacement: pane=%v, result=%+v, error=%v", pane, result, err)
			}
			wantCalls := "run " + label + " " + window + " " + block + "\nclose " + block + "\n"
			if readErr != nil || withoutRecoveryCaptures(string(calls)) != wantCalls {
				t.Fatalf("Rex effects = %q, %v, want %q", calls, readErr, wantCalls)
			}
			if next, ok := current.CurrentAgent(result.Current()); !ok || next.Ref.Pane != staffing.PaneRef(pane) {
				t.Fatalf("replacement was not registered: %+v", next)
			}
		})
	}
}

// Captures are reads. Every other command in the log must match the asserted effects.
func withoutRecoveryCaptures(log string) string {
	var effects strings.Builder
	for line := range strings.SplitAfterSeq(log, "\n") {
		if !strings.HasPrefix(line, "capture ") {
			effects.WriteString(line)
		}
	}
	return effects.String()
}

// Use a private tty so the adapter can read process start and tty access
// through /bin/ps and stat without depending on the terminal running the tests.
func recoveryTestTTY(t *testing.T) (pid int, device string) {
	t.Helper()
	const report = `printf "%s %s\n" "$$" "$(tty)"; read -r done; exit 0`
	var args []string
	switch runtime.GOOS {
	case "darwin":
		args = []string{"-q", "/dev/null", "/bin/sh", "-c", report}
	case "linux":
		args = []string{"-q", "-c", "/bin/sh -c '" + report + "'", "/dev/null"}
	default:
		t.Skip("private test tty needs Darwin or Linux script")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, "/usr/bin/script", args...)
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = in.Write([]byte("\n"))
		_ = cmd.Wait()
	})
	lines := bufio.NewScanner(out)
	for lines.Scan() {
		parts := strings.Fields(lines.Text())
		if len(parts) != 2 || !strings.HasPrefix(parts[1], "/dev/") {
			continue
		}
		pid, err := strconv.Atoi(parts[0])
		if err == nil && pid > 0 {
			return pid, parts[1]
		}
	}
	t.Fatalf("private tty did not report its device: %v", lines.Err())
	return 0, ""
}
