package app

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/app/teststate"
	"github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/recovery"
	"github.com/aq2bq/hergy/internal/rexclient"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter/rexdriver"
	"github.com/aq2bq/hergy/internal/staffing/startrequest"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
)

func TestRexCommandBaselineAfterLayoutChanges(t *testing.T) {
	for _, tc := range []struct {
		scene, status, tell, refresh, down, up string
		watched                                []string
	}{
		{"pane rename", "demo-lead: not running", "no matching block", "lead has no pane",
			"would close: 3", "is already running", []string{"demo-builder"}},
		{"pane move", "demo-lead: not running", "no matching block", "lead has no pane",
			"would close: 3", "is already running", []string{"demo-builder"}},
		{"tab rename", "no teams are running", `no running team "demo"`, `no running team "demo"`,
			"would close: 3", "live agent names already in use", []string{"demo-builder", "demo-lead"}},
		{"tab and panes rename", "no teams are running", `no running team "demo"`, `no running team "demo"`,
			"would close: 3", "", nil},
		{"worker pane move", "workers: 0", "neither a member nor a worker", "",
			"would close: 5", "is already running", []string{"demo-a", "demo-b", "demo-c"}},
		{"session move", "no teams are running", `no running team "demo"`, `no running team "demo"`,
			"nothing to close", "", nil},
	} {
		t.Run(tc.scene, func(t *testing.T) {
			f := newFixture(t)
			recipient, refresh := "lead", "lead"
			if tc.scene == "worker pane move" {
				receiptTeam(t, f)
				recipient, refresh = "helper", "a"
			} else {
				mustRun(t, "new", "demo")
			}
			root := teststate.RexLaunch(t)
			env := serveEnv(t)
			startRexTestTeam(t, env, "demo")
			if tc.scene == "worker pane move" {
				member := MemberInput{Env: env, Team: opsTeam(t, "demo"), Timeout: 2000, Now: fixedOpsTime}
				if _, err := Hire(t.Context(), HireInput{MemberInput: member, Name: "helper", From: "a",
					Purpose: "research", Task: "Check the outline."}); err != nil {
					t.Fatal(err)
				}
			}
			saved := teamState(t, "demo")
			lead := requireRexIdentityAttempt(t, saved, "demo-"+refresh)
			switch tc.scene {
			case "pane rename":
				changeRexPane(t, root, lead, "rename")
			case "pane move":
				changeRexPane(t, root, lead, "move")
			case "tab rename", "tab and panes rename":
				writeFile(t, filepath.Join(root, lead.WindowID), "renamed-tab\n")
				if tc.scene == "tab and panes rename" {
					builder := requireRexIdentityAttempt(t, saved, "demo-builder")
					for _, a := range []staffingfile.RexAttempt{lead, builder} {
						writeFile(t, filepath.Join(root, a.BlockID), "renamed-"+a.Label+" "+a.WindowID+"\n")
					}
				}
			case "worker pane move":
				worker := requireRexIdentityAttempt(t, saved, "demo-helper")
				writeFile(t, filepath.Join(root, worker.BlockID), worker.Label+" "+lead.WindowID+"\n")
				if err := os.Remove(filepath.Join(root, worker.WindowID)); err != nil {
					t.Fatal(err)
				}
			case "session move":
				writeFile(t, filepath.Join(root, "session."+lead.WindowID), teststate.SecondLaunchSession+"\n")
			}

			t.Run("status", func(t *testing.T) {
				args := []string{"status", "--lang", "en"}
				if tc.scene == "pane rename" || tc.scene == "pane move" {
					args = append(args, "demo")
				}
				out := mustRun(t, args...)
				if !strings.Contains(out, tc.status) || (tc.scene == "worker pane move" && strings.Contains(out, "demo-helper")) {
					t.Fatalf("status = %s, want %q", out, tc.status)
				}
			})
			t.Run("tell", func(t *testing.T) {
				assertRexIdentityCommand(t, tc.tell, "tell", recipient, "Check the outline.", "--team", "demo", "--lang", "en")
			})
			t.Run("refresh", func(t *testing.T) {
				assertRexIdentityCommand(t, tc.refresh, "refresh", refresh, "--dry", "--team", "demo", "--lang", "en")
			})
			t.Run("watcher", func(t *testing.T) {
				assertRexIdentityWatcher(t, saved, tc.watched)
				if tc.status == "no teams are running" {
					ctx, cancel := context.WithCancel(t.Context())
					cancel()
					err := WatchTurns(ctx, WatchInput{Env: env, Team: opsTeam(t, "demo")})
					if err == nil || !strings.Contains(err.Error(), `no running team "demo"`) {
						t.Fatalf("watcher restart = %v", err)
					}
				}
			})
			t.Run("down preview", func(t *testing.T) {
				if out := mustRun(t, "down", "demo", "--dry", "--lang", "en"); !strings.Contains(out, tc.down) {
					t.Fatalf("down = %s, want %q", out, tc.down)
				}
				if tc.scene == "worker pane move" {
					target, err := ResolveDown(downInput("demo"))
					if err != nil {
						t.Fatal(err)
					}
					result, err := DownTeam(t.Context(), DownInput{Env: env, Target: target, Dry: true, Timeout: 2000})
					if err != nil || result.Closed != (DownClosed{Members: 4, Watchers: 1}) {
						t.Fatalf("team down classifies the moved worker as %+v, err = %v", result.Closed, err)
					}
					worker, err := ResolveDown(downInput("helper"))
					if err != nil {
						t.Fatal(err)
					}
					result, err = DownWorker(t.Context(), DownInput{Env: env, Target: worker, Dry: true, Timeout: 2000})
					if err != nil || result.Closed != (DownClosed{Workers: 1}) {
						t.Fatalf("worker down preview for the moved worker = %+v, %v", result.Closed, err)
					}
				}
			})
			t.Run("up again", func(t *testing.T) {
				in := StartInput{Env: env, Now: fixedOpsTime, Request: startrequest.Request{Definition: fixtureDefinitionName(),
					Destination: place.ExistingRexSession(teststate.LaunchSession), Timeout: 2000}}
				_, err := StartTeam(t.Context(), in)
				if tc.up == "" && err != nil || tc.up != "" && (err == nil || !strings.Contains(err.Error(), tc.up)) {
					t.Fatalf("up = %v, want %q", err, tc.up)
				}
				after := teamState(t, "demo")
				if (after.Generation() != saved.Generation()) != (tc.up == "") {
					t.Fatalf("generation after up = %s, before = %s", after.Generation(), saved.Generation())
				}
				for _, a := range saved.RexAttempts() {
					if _, err := os.Stat(filepath.Join(root, a.BlockID)); err != nil {
						t.Fatalf("up touched the original pane %s: %v", a.Label, err)
					}
				}
			})
		})
	}
}

func TestRexRosterOmitsAnObservedWorkerInTheTeamTab(t *testing.T) {
	f := newFixture(t)
	receiptTeam(t, f)
	root := teststate.RexLaunch(t)
	startRexTestTeam(t, serveEnv(t), "demo")
	saved := teamState(t, "demo")
	member := requireRexIdentityAttempt(t, saved, "demo-a")

	// Make the worker observable in the destination window to isolate roster
	// classification from the separate recorded-window visibility check.
	const worker, block = "demo-helper", teststate.LaunchCaller
	hired := teststate.Worker{Name: worker, From: "a", Tab: "worker:demo/helper", Time: activityNow}
	if err := teststate.Hire("demo", hired); err != nil {
		t.Fatal(err)
	}
	if err := teststate.PlaceRex("demo", worker, member.Kind, member.WindowID, block); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(root, block), worker+" "+member.WindowID+"\n")
	saved = teamState(t, "demo")
	if _, ok := saved.Staffing().HiredWorker(worker); !ok {
		t.Fatal("missing worker in the launch")
	}
	assertRexIdentityWatcher(t, saved, []string{"demo-a", "demo-b", "demo-c", worker})
	if out := mustRun(t, "status", "--lang", "en"); !strings.Contains(out, "workers: 0") {
		t.Fatalf("status of an observed worker in the team tab = %s", out)
	}
	assertRexIdentityCommand(t, "neither a member nor a worker", "tell", "helper", "Check the outline.", "--team", "demo", "--lang", "en")
}

func requireRexIdentityAttempt(t *testing.T, run staffingfile.Reading, label string) staffingfile.RexAttempt {
	t.Helper()
	a, ok := run.RexAttempt(label)
	if !ok || a.BlockID == "" {
		t.Fatalf("missing placed invocation for %s", label)
	}
	return a
}

func assertRexIdentityCommand(t *testing.T, wantError string, args ...string) {
	t.Helper()
	out, stderr, code := run(args...)
	if wantError == "" && code != 0 || wantError != "" && (code == 0 || !strings.Contains(stderr, wantError)) {
		t.Fatalf("%v = %d %s\n%s, want error %q", args, code, out, stderr, wantError)
	}
}

func assertRexIdentityWatcher(t *testing.T, saved staffingfile.Reading, want []string) {
	t.Helper()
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
	var seen []string
	for _, agent := range snapshot.Agents {
		seen = append(seen, agent.Name.String())
	}
	slices.Sort(seen)
	if !slices.Equal(seen, want) {
		t.Fatalf("turn feed live agents = %v, want %v", seen, want)
	}
	for _, o := range observeTurnProcesses(snapshot).Recovery {
		if slices.Contains(want, o.Agent.Member.Name) {
			if o.Presence != recovery.Live || o.Report != recovery.ReadyReport {
				t.Errorf("live recovery reading = %+v", o)
			}
		} else if o.Presence != recovery.Unavailable || o.Report != recovery.NoReport {
			t.Errorf("missing recovery reading = %+v", o)
		}
	}
}

func TestRexDownAfterSessionMoveLeavesTheMovedPanes(t *testing.T) {
	newFixture(t)
	mustRun(t, "new", "demo")
	root := teststate.RexLaunch(t)
	env := serveEnv(t)
	startRexTestTeam(t, env, "demo")
	saved := teamState(t, "demo")
	lead := requireRexIdentityAttempt(t, saved, "demo-lead")
	writeFile(t, filepath.Join(root, "session."+lead.WindowID), teststate.SecondLaunchSession+"\n")
	target, err := ResolveDown(downInput("demo"))
	if err != nil {
		t.Fatal(err)
	}
	res, err := DownTeam(t.Context(), DownInput{Env: env, Target: target, Timeout: 2000})
	if err != nil || res.Closed != (DownClosed{}) {
		t.Fatalf("down = %+v, %v", res.Closed, err)
	}
	store, err := staffingfile.Open()
	if err != nil {
		t.Fatal(err)
	}
	if _, found, err := store.Read(saved.Name()); err != nil || found {
		t.Fatalf("registration after down: found=%t, err=%v", found, err)
	}
	for _, a := range saved.RexAttempts() {
		if _, err := os.Stat(filepath.Join(root, a.BlockID)); err != nil {
			t.Fatalf("moved pane %s was closed: %v", a.Label, err)
		}
	}
}
