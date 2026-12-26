package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/app/teststate"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter/rexdriver"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
)

const movedRexWindow = "window:01a27827-3a5c-74e5-a45d-90b85942a5ff"

// Change the fake Rex layout independently of the saved invocation.
func changeRexPane(t *testing.T, root string, a staffingfile.RexAttempt, edit string) {
	t.Helper()
	label, window := a.Label, a.WindowID
	switch edit {
	case "rename":
		label = "renamed"
	case "move":
		window = movedRexWindow
		writeFile(t, filepath.Join(root, window), "another tab\n")
	default:
		t.Fatalf("unknown layout change %q", edit)
	}
	writeFile(t, filepath.Join(root, a.BlockID), label+" "+window+"\n")
}

func TestRexMemberSenderAndRefreshFollowPaneLayoutChanges(t *testing.T) {
	for _, edit := range []string{"rename", "move"} {
		t.Run(edit, func(t *testing.T) {
			newFixture(t)
			mustRun(t, "new", "demo")
			root := teststate.RexLaunch(t)
			env := serveEnv(t)
			startRexTestTeam(t, env, "demo")
			saved := teamState(t, "demo")
			lead := requireRexIdentityAttempt(t, saved, "demo-lead")
			builder := requireRexIdentityAttempt(t, saved, "demo-builder")
			changeRexPane(t, root, lead, edit)
			t.Run("tell from member", func(t *testing.T) {
				t.Setenv("REX_BLOCK", lead.BlockID)
				in := TellInput{MemberInput: MemberInput{Env: env, Instance: opsTeam(t, "demo"), Member: "builder"}, Body: "Check the outline."}
				out, err := Tell(t.Context(), in)
				if err != nil || out.From.String() != lead.Label || out.To.String() != builder.Label {
					t.Fatalf("tell = %+v, %v", out, err)
				}
				assertRexIdentityPrompt(t, root, builder.BlockID, "From demo-lead: "+in.Body)
			})
			t.Run("refresh", func(t *testing.T) {
				in := MemberInput{Env: env, Instance: opsTeam(t, "demo"), Member: "lead", Timeout: 2000, Now: fixedOpsTime}
				if _, err := Refresh(t.Context(), in); err != nil {
					t.Fatal(err)
				}
				window := lead.WindowID
				if edit == "move" {
					window = movedRexWindow
				}
				next := requireRexIdentityAttempt(t, teamState(t, "demo"), lead.Label)
				if next.BlockID == lead.BlockID || next.WindowID != window {
					t.Fatalf("refresh placed %+v, want new block in %s", next, window)
				}
				if _, err := os.Stat(filepath.Join(root, lead.BlockID)); !os.IsNotExist(err) {
					t.Fatalf("old pane after refresh: %v", err)
				}
			})
		})
	}
}

func TestRexTeamDownAfterPaneLayoutChanges(t *testing.T) {
	for _, tc := range []struct {
		name, edit string
		retained   bool
	}{
		{name: "rename", edit: "rename"},
		{name: "move", edit: "move"},
		{name: "move and keep the pane visible", edit: "move", retained: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			newFixture(t)
			mustRun(t, "new", "demo")
			root := teststate.RexLaunch(t)
			env := serveEnv(t)
			startRexTestTeam(t, env, "demo")
			saved := teamState(t, "demo")
			lead, ok := saved.RexAttempt("demo-lead")
			if !ok {
				t.Fatal("missing lead invocation")
			}
			changeRexPane(t, root, lead, tc.edit)
			neighborWindow := lead.WindowID
			if tc.edit == "move" {
				neighborWindow = movedRexWindow
			}
			neighborPath := filepath.Join(root, teststate.LaunchCaller)
			writeFile(t, neighborPath, lead.Label+" "+neighborWindow+"\n")

			out := mustRun(t, "down", "demo", "--dry", "--lang", "en")
			if !strings.Contains(out, "demo-lead: would close") {
				t.Fatalf("dry down = %s", out)
			}
			target, err := ResolveDown(downInput("demo"))
			if err != nil {
				t.Fatal(err)
			}
			if tc.retained {
				writeFile(t, filepath.Join(root, "keep-block"), lead.BlockID+"\n")
			}
			now := activityNow
			result, err := DownInstance(t.Context(), DownInput{Env: env, Target: target, Timeout: 200,
				Now: func() time.Time { return now }, Pause: func(d time.Duration) { now = now.Add(d) }})
			if (err != nil) != tc.retained || result.Closed.Members != 2 || !strings.Contains(result.Output, "demo-lead") {
				t.Fatalf("down = %+v, %v", result, err)
			}
			trace := calls(t, filepath.Join(root, "calls"))
			_, statErr := os.Stat(filepath.Join(root, lead.BlockID))
			if !strings.Contains(trace, "close "+lead.BlockID) || (tc.retained && statErr != nil) ||
				(!tc.retained && !os.IsNotExist(statErr)) {
				t.Fatalf("unexpected state of changed pane after down: stat = %v; Rex calls = %s", statErr, trace)
			}
			if _, err := os.Stat(neighborPath); err != nil || strings.Contains(trace, "close "+teststate.LaunchCaller) {
				t.Fatalf("unregistered pane was closed: stat = %v; Rex calls = %s", err, trace)
			}
			store, err := staffingfile.Open()
			if err != nil {
				t.Fatal(err)
			}
			if current, found, err := store.Read(saved.Name()); err != nil || found != tc.retained ||
				(found && current.Generation() != saved.Generation()) {
				t.Fatalf("registration after down: found=%t, generation=%s, err=%v", found, current.Generation(), err)
			}
		})
	}
}

func TestRexWorkerDownTabUsesTheObservedWindow(t *testing.T) {
	f := newFixture(t)
	receiptTeam(t, f)
	root := teststate.RexLaunch(t)
	env := serveEnv(t)
	startRexTestTeam(t, env, "demo")
	in := MemberInput{Env: env, Instance: opsTeam(t, "demo"), Timeout: 2000, Now: fixedOpsTime}
	if _, err := Hire(t.Context(), HireInput{MemberInput: in, Name: "helper", From: "a",
		Purpose: "research", Task: "Check the outline."}); err != nil {
		t.Fatal(err)
	}
	saved := teamState(t, "demo")
	worker, ok := saved.RexAttempt("demo-helper")
	if !ok {
		t.Fatal("missing worker invocation")
	}
	plan, ok := saved.Staffing().PlanWorkerDown(worker.Label)
	if !ok {
		t.Fatal("missing worker plan")
	}
	changeRexPane(t, root, worker, "move")
	neighbor := filepath.Join(root, teststate.LaunchCaller)
	writeFile(t, neighbor, worker.Label+" "+movedRexWindow+"\n")

	driver, err := rexdriver.OpenLaunch(t.Context(), saved.Staffing())
	if err != nil {
		t.Fatal(err)
	}
	trace := filepath.Join(root, "calls")
	before := calls(t, trace)
	if err := driver.CloseWorkerDownTab(worker.WindowID, plan); err != nil || calls(t, trace) != before {
		t.Fatalf("close of old window followed the moved pane: %v; Rex calls = %s", err, calls(t, trace))
	}
	if err := driver.CloseWorkerDownTab(movedRexWindow, plan); err != nil || calls(t, trace) != before+"close "+worker.BlockID+"\n" {
		t.Fatalf("close of the observed window did not close the worker: %v; Rex calls = %s", err, calls(t, trace))
	}
	if _, err := os.Stat(neighbor); err != nil {
		t.Fatalf("unregistered neighbor was closed: %v", err)
	}
}

func TestRexWatcherCleanupPendingAfterPaneLayoutChanges(t *testing.T) {
	for _, edit := range []string{"rename", "move"} {
		t.Run(edit, func(t *testing.T) {
			for _, exited := range []bool{false, true} {
				t.Run(fmt.Sprintf("exited=%t", exited), func(t *testing.T) {
					f := newCleanupWatcherFixture(t)
					changeRexPane(t, f.root, f.old, edit)
					oldPath := filepath.Join(f.root, f.old.BlockID)
					process := `{"foreground":{"pid":31,"name":"codex"}}`
					if exited {
						process = `{"last_exit":{"exit_code":0}}`
					}
					writeFile(t, oldPath+".process", process)
					f.watch(t, func() bool { return false })

					saved, pending := teamState(t, "demo").Staffing().Registration().Replacements[f.old.Label]
					_, err := os.Stat(oldPath)
					got := calls(t, filepath.Join(f.root, "calls"))
					if exited {
						if pending || !os.IsNotExist(err) || got != "close "+f.old.BlockID+"\n" {
							t.Fatalf("cleanup of exited old pane = %+v, %v; Rex calls = %q", saved, err, got)
						}
					} else if err != nil || !pending || saved.Stage != staffing.CleanupPending ||
						string(saved.Previous.Pane) != f.old.BlockID || got != "" {
						t.Fatalf("cleanup of live old pane = %+v, %v; Rex calls = %q", saved, err, got)
					}
				})
			}
		})
	}
}
