package app

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/app/teststate"
	"github.com/aq2bq/hergy/internal/recovery"
	"github.com/aq2bq/hergy/internal/rexclient"
	"github.com/aq2bq/hergy/internal/staffing"
	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"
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

func TestRexMemberReadsAfterPaneLayoutChanges(t *testing.T) {
	for _, edit := range []string{"rename", "move"} {
		t.Run(edit, func(t *testing.T) {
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
			changeRexPane(t, root, lead, edit)
			trace := filepath.Join(root, "calls")
			before := calls(t, trace)

			t.Run("status", func(t *testing.T) {
				out := mustRun(t, "status", "demo", "--lang", "en")
				if !strings.Contains(out, "demo-lead: not running") || !strings.Contains(out, "demo-builder: idle") {
					t.Fatalf("status = %s", out)
				}
			})
			t.Run("tell to member", func(t *testing.T) {
				in := TellInput{MemberInput: MemberInput{Env: env, Team: opsTeam(t, "demo"), Member: "lead"}, Body: "Check the outline."}
				if out, err := Tell(t.Context(), in); !staffingrex.Is(err, staffingrex.Gone) || out.Queued || calls(t, trace) != before {
					t.Fatalf("tell = %+v, %v; Rex calls = %s", out, err, calls(t, trace))
				}
			})
			t.Run("refresh", func(t *testing.T) {
				out, stderr, code := run("refresh", "lead", "--team", "demo", "--lang", "en")
				if code == 0 || !strings.Contains(stderr, "lead has no pane") || calls(t, trace) != before {
					t.Fatalf("refresh = %d %s\n%s; Rex calls = %s", code, out, stderr, calls(t, trace))
				}
			})
			t.Run("watcher", func(t *testing.T) {
				driver, err := rexdriver.OpenLaunch(t.Context(), saved.Staffing())
				if err != nil {
					t.Fatal(err)
				}
				endpoint, err := rexclient.Endpoint(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				feed, err := driver.TurnFeed(t.Context(), endpoint)
				if err != nil {
					t.Fatal(err)
				}
				defer feed.Close()
				snapshot, _, err := feed.CurrentWithProcesses(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				if len(snapshot.Agents) != 1 || snapshot.Agents[0].Name.String() != "demo-builder" ||
					slices.ContainsFunc(snapshot.Panes, func(p staffingrex.Pane) bool { return p.ID.String() == lead.BlockID }) {
					t.Fatalf("turn feed = %+v, %+v", snapshot.Agents, snapshot.Panes)
				}
				observed := observeTurnProcesses(snapshot)
				i := slices.IndexFunc(observed.Recovery, func(o recovery.Observation) bool { return o.Agent.Member.Name == lead.Label })
				if i < 0 || string(observed.Recovery[i].Agent.Pane) != lead.BlockID ||
					observed.Recovery[i].Presence != recovery.Unavailable || observed.Recovery[i].Report != recovery.NoReport {
					t.Fatalf("recovery observations = %+v", observed.Recovery)
				}
			})
			t.Run("tell from member", func(t *testing.T) {
				t.Setenv("REX_BLOCK", lead.BlockID)
				in := TellInput{MemberInput: MemberInput{Env: env, Team: opsTeam(t, "demo"), Member: "builder"}, Body: "Check the outline."}
				out, err := Tell(t.Context(), in)
				prompt := readFile(t, filepath.Join(root, "last-prompt.json"))
				if err != nil || out.From.String() != "" || out.To.String() != "demo-builder" ||
					!strings.Contains(prompt, "From the human: "+in.Body) || calls(t, trace) != before+"prompt demo-builder\n" {
					t.Fatalf("tell = %+v, %v; prompt = %s", out, err, prompt)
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
			result, err := DownTeam(t.Context(), DownInput{Env: env, Target: target, Timeout: 200,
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
	in := MemberInput{Env: env, Team: opsTeam(t, "demo"), Timeout: 2000, Now: fixedOpsTime}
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

					saved := teamState(t, "demo").Staffing().Registration().Replacements[f.old.Label]
					if _, err := os.Stat(oldPath); err != nil || saved.Stage != staffing.CleanupPending || string(saved.Previous.Pane) != f.old.BlockID {
						t.Fatalf("old pane or pending cleanup missing: %+v, %v", saved, err)
					}
					if got := calls(t, filepath.Join(f.root, "calls")); got != "" {
						t.Fatalf("unexpected Rex calls: %q", got)
					}
				})
			}
		})
	}
}
