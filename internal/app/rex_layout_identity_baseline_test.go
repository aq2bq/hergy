package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/app/teststate"
	displaystatus "github.com/aq2bq/hergy/internal/display/status"
	"github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/recovery"
	"github.com/aq2bq/hergy/internal/rexclient"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter/rexdriver"
	"github.com/aq2bq/hergy/internal/staffing/startrequest"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
)

func TestRexCommandsFollowRegisteredPaneIdentity(t *testing.T) {
	for _, tc := range []struct {
		scene, status string
		offsite       bool
		watched       []string
	}{
		{"pane rename", "demo-lead: idle", false, []string{"demo-builder", "demo-lead"}},
		{"pane move", "demo-lead: idle", false, []string{"demo-builder", "demo-lead"}},
		{"tab rename", "demo-lead: idle", false, []string{"demo-builder", "demo-lead"}},
		{"tab and panes rename", "demo-lead: idle", false, []string{"demo-builder", "demo-lead"}},
		{"worker pane move", "workers: 1", false, []string{"demo-a", "demo-b", "demo-c", "demo-helper"}},
		{"session move", "second-fixture", true, nil},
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
				member := MemberInput{Env: env, Instance: opsTeam(t, "demo"), Timeout: 2000, Now: fixedOpsTime}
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
				if tc.scene != "worker pane move" {
					args = append(args, "demo")
				}
				out := mustRun(t, args...)
				if !strings.Contains(out, tc.status) {
					t.Fatalf("status = %s, want %q", out, tc.status)
				}
			})
			t.Run("tell", func(t *testing.T) {
				if tc.offsite {
					assertRexIdentityMoveGuidance(t, "tell", recipient, "Check the outline.", "--team", "demo", "--lang", "en")
					return
				}
				a := requireRexIdentityAttempt(t, saved, "demo-"+recipient)
				mustRun(t, "tell", recipient, "Check the outline.", "--team", "demo", "--lang", "en")
				assertRexIdentityPrompt(t, root, a.BlockID, "Check the outline.")
			})
			t.Run("refresh", func(t *testing.T) {
				args := []string{"refresh", refresh, "--dry", "--team", "demo", "--lang", "en"}
				if tc.offsite {
					assertRexIdentityMoveGuidance(t, args...)
					return
				}
				mustRun(t, args...)
			})
			t.Run("watcher", func(t *testing.T) {
				assertRexIdentityWatcher(t, saved, tc.watched)
				if tc.scene != "session move" {
					ctx, cancel := context.WithCancel(t.Context())
					cancel()
					if err := WatchTurns(ctx, WatchInput{Env: env, Instance: opsTeam(t, "demo")}); err != nil {
						t.Fatalf("watcher restart = %v", err)
					}
				}
			})
			t.Run("down preview", func(t *testing.T) {
				wouldClose := "would close: 3"
				if tc.scene == "worker pane move" {
					wouldClose = "would close: 5"
				}
				if out := mustRun(t, "down", "demo", "--dry", "--lang", "en"); !strings.Contains(out, wouldClose) {
					t.Fatalf("down = %s, want %q", out, wouldClose)
				}
				if tc.scene == "worker pane move" {
					target, err := ResolveDown(downInput("demo"))
					if err != nil {
						t.Fatal(err)
					}
					result, err := DownInstance(t.Context(), DownInput{Env: env, Target: target, Dry: true, Timeout: 2000})
					if err != nil || result.Closed != (staffing.DownCounts{Members: 3, Workers: 1, Watchers: 1}) {
						t.Fatalf("team down classifies the moved worker as %+v, err = %v", result.Closed, err)
					}
					worker, err := ResolveDown(downInput("helper"))
					if err != nil {
						t.Fatal(err)
					}
					result, err = DownWorker(t.Context(), DownInput{Env: env, Target: worker, Dry: true, Timeout: 2000})
					if err != nil || result.Closed != (staffing.DownCounts{Workers: 1}) {
						t.Fatalf("worker down preview for the moved worker = %+v, %v", result.Closed, err)
					}
				}
			})
			t.Run("up again", func(t *testing.T) {
				in := StartInput{Env: env, Now: fixedOpsTime, Request: startrequest.Request{Template: fixtureTemplateName(),
					Destination: place.ExistingRexSession(teststate.LaunchSession), Timeout: 2000}}
				_, err := StartInstance(t.Context(), in)
				if err == nil || !strings.Contains(err.Error(), "is already running") {
					t.Fatalf("up did not report the existing launch: %v", err)
				}
				after := teamState(t, "demo")
				if after.Generation() != saved.Generation() {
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

func TestRexRosterRecognizesAnObservedWorkerInTheTeamTab(t *testing.T) {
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
	if out := mustRun(t, "status", "--lang", "en"); !strings.Contains(out, "workers: 1") {
		t.Fatalf("status of an observed worker in the team tab = %s", out)
	}
	mustRun(t, "tell", "helper", "Check the outline.", "--team", "demo", "--lang", "en")
	assertRexIdentityPrompt(t, root, block, "Check the outline.")
}

func TestRexStatusReadsMovedMembersAndKeepsTheLocalWorker(t *testing.T) {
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
	member := requireRexIdentityAttempt(t, saved, "demo-a")
	worker := requireRexIdentityAttempt(t, saved, "demo-helper")
	writeFile(t, filepath.Join(root, member.BlockID+".status"), teststate.LaunchStatus("working"))
	exited := requireRexIdentityAttempt(t, saved, "demo-b")
	writeFile(t, filepath.Join(root, exited.BlockID+".process"), `{"last_exit":{"exit_code":0}}`)
	windowSession := filepath.Join(root, "session."+member.WindowID)
	writeFile(t, windowSession, teststate.SecondLaunchSession+"\n")

	t.Run("text", func(t *testing.T) {
		list := mustRun(t, "status", "--lang", "en")
		if !strings.Contains(list, "team instance: demo") || !strings.Contains(list, "second-fixture") {
			t.Errorf("moved team list status = %s", list)
		}
		out := mustRun(t, "status", "demo", "--lang", "en")
		if strings.Count(out, "rex window move") != 1 || !strings.Contains(out, "--to") {
			t.Fatalf("move guidance = %s", out)
		}
		var moved, local string
		for line := range strings.SplitSeq(out, "\n") {
			if strings.HasPrefix(line, "demo-a:") {
				moved = line
			}
			if strings.HasPrefix(line, "demo-helper:") {
				local = line
			}
		}
		if !strings.Contains(moved, "working") || !strings.Contains(moved, "second-fixture") ||
			!strings.Contains(local, "idle") || strings.Contains(local, "second-fixture") {
			t.Fatalf("placed member and worker status = %s", out)
		}
	})
	t.Run("operation", func(t *testing.T) {
		report, err := Status(t.Context(), StatusInput{MemberInput: in, Now: fixedOpsTime})
		if err != nil || len(report) != 1 {
			t.Fatalf("status = %+v, %v", report, err)
		}
		team := report[0]
		if team.Members != 3 || team.Workers != 1 || len(team.Rows) != 4 ||
			!strings.Contains(team.MoveHint, "rex window move "+member.WindowID) {
			t.Fatalf("team status = %+v", team)
		}
		moved := &displaystatus.Session{ID: teststate.SecondLaunchSession, Label: "second-fixture"}
		for _, want := range []struct {
			name, state string
			live        bool
			session     *displaystatus.Session
		}{
			{member.Label, "working", true, moved},
			{exited.Label, "", false, moved},
			{worker.Label, "idle", true, nil},
		} {
			index := slices.IndexFunc(team.Rows, func(row displaystatus.Row) bool { return row.Name == want.name })
			if index < 0 {
				t.Errorf("no status for %s", want.name)
				continue
			}
			row := team.Rows[index]
			sameSession := row.Session == want.session ||
				row.Session != nil && want.session != nil && *row.Session == *want.session
			if row.State != want.state || row.Live != want.live || !sameSession {
				t.Errorf("status for %s = %+v, want %q, live %t and session %+v", want.name, row, want.state, want.live, want.session)
			}
		}
	})
	t.Run("json", func(t *testing.T) {
		type workspace struct {
			ID    string `json:"ID"`
			Label string `json:"Label"`
		}
		type row struct {
			Name    string          `json:"Name"`
			State   string          `json:"State"`
			Live    bool            `json:"Live"`
			Worker  bool            `json:"Worker"`
			Session json.RawMessage `json:"Session"`
		}
		var report struct {
			Instance string `json:"team"`
			Members  []row  `json:"Members"`
		}
		out := mustRun(t, "status", "demo", "--json", "--lang", "en")
		if err := json.Unmarshal([]byte(out), &report); err != nil {
			t.Fatal(err)
		}
		if report.Instance != "demo" || len(report.Members) != 4 || strings.Contains(out, `"other_sessions"`) {
			t.Fatalf("status roster = %s", out)
		}
		for _, member := range report.Members {
			if member.Live != (member.Name != exited.Label) {
				t.Errorf("%s liveness = %t", member.Name, member.Live)
			}
			switch member.Name {
			case worker.Label:
				if !member.Worker || len(member.Session) != 0 || member.State != "idle" {
					t.Errorf("local worker = %+v", member)
				}
			default:
				var session workspace
				if err := json.Unmarshal(member.Session, &session); err != nil || member.Worker ||
					session != (workspace{teststate.SecondLaunchSession, "second-fixture"}) {
					t.Errorf("moved %s session = %+v, err = %v", member.Name, session, err)
				}
				want := "idle"
				switch member.Name {
				case "demo-a":
					want = "working"
				case exited.Label:
					want = "not running"
				}
				if member.State != want {
					t.Errorf("moved %s state = %q, want %q", member.Name, member.State, want)
				}
			}
		}
	})
	t.Run("after moving the tab back", func(t *testing.T) {
		writeFile(t, windowSession, teststate.LaunchSession+"\n")
		if out := mustRun(t, "status", "demo", "--lang", "en"); strings.Contains(out, "second-fixture") ||
			!strings.Contains(out, "demo-a: working") {
			t.Fatalf("status after returning = %s", out)
		}
		mustRun(t, "tell", "a", "Check the outline.", "--team", "demo", "--lang", "en")
		assertRexIdentityPrompt(t, root, member.BlockID, "Check the outline.")
		writeFile(t, filepath.Join(root, member.BlockID+".status"), teststate.LaunchStatus("idle"))
		in.Member = "a"
		if _, err := Refresh(t.Context(), in); err != nil {
			t.Fatal(err)
		}
		restarted := requireRexIdentityAttempt(t, teamState(t, "demo"), member.Label)
		if restarted.BlockID == member.BlockID || restarted.WindowID != member.WindowID {
			t.Fatalf("refresh after returning kept the old block or moved the window: %+v", restarted)
		}
	})
}

func TestRexRetainsLaunchWhenMovedPaneLocationCannotBeRead(t *testing.T) {
	for _, command := range []string{"status", "up", "down"} {
		t.Run(command, func(t *testing.T) {
			newFixture(t)
			mustRun(t, "new", "demo")
			root := teststate.RexLaunch(t)
			in := rexIdentityStartInput(t)
			startRexTestTeam(t, in.Env, "demo")
			saved := teamState(t, "demo")
			member := requireRexIdentityAttempt(t, saved, "demo-lead")
			writeFile(t, filepath.Join(root, "session."+member.WindowID), teststate.SecondLaunchSession+"\n")
			writeFile(t, filepath.Join(root, "fail-resolve"), member.BlockID+"\n")

			switch command {
			case "status":
				assertRexIdentityLocationFailure(t, "status", "demo", "--lang", "en")
			case "up":
				if _, err := StartInstance(t.Context(), in); err == nil {
					t.Error("up admitted a replacement after target.resolve failed")
				}
			case "down":
				target, err := ResolveDown(downInput("demo"))
				if err == nil {
					_, err = DownInstance(t.Context(), DownInput{Env: in.Env, Target: target, Timeout: 2000})
				}
				if err == nil {
					t.Error("down treated a lookup error as confirmed absence")
				}
			}
			if current := teamState(t, "demo"); current.Generation() != saved.Generation() {
				t.Fatalf("%s displaced the launch whose location could not be read", command)
			}
			if _, err := os.Stat(filepath.Join(root, member.BlockID)); err != nil {
				t.Fatalf("%s lost the moved pane: %v", command, err)
			}
		})
	}
}

func assertRexIdentityLocationFailure(t *testing.T, args ...string) {
	t.Helper()
	out, stderr, code := run(args...)
	if code == 0 || strings.Contains(out+stderr, "no running team") {
		t.Errorf("%v = %d %s\n%s; want a Rex read error", args, code, out, stderr)
	}
}

func requireRexIdentityAttempt(t *testing.T, run staffingfile.Reading, label string) staffingfile.RexAttempt {
	t.Helper()
	a, ok := run.RexAttempt(label)
	if !ok || a.BlockID == "" {
		t.Fatalf("missing placed invocation for %s", label)
	}
	return a
}

func assertRexIdentityMoveGuidance(t *testing.T, args ...string) {
	t.Helper()
	out, stderr, code := run(args...)
	if code == 0 || !strings.Contains(stderr, "second-fixture") ||
		!strings.Contains(stderr, "rex window move") || !strings.Contains(stderr, "--to") {
		t.Fatalf("%v = %d %s\n%s; want current session and return instructions", args, code, out, stderr)
	}
}

func assertRexIdentityPrompt(t *testing.T, root, block, body string) {
	t.Helper()
	var sent struct {
		Block string `json:"Block"`
		Text  string `json:"Text"`
	}
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(root, "last-prompt.json"))), &sent); err != nil {
		t.Fatal(err)
	}
	if sent.Block != block || !strings.Contains(sent.Text, body) {
		t.Fatalf("prompt = %+v, want block %s and text %q", sent, block, body)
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

func TestRexDownClosesPanesInTheirCurrentSession(t *testing.T) {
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
	res, err := DownInstance(t.Context(), DownInput{Env: env, Target: target, Timeout: 2000})
	if err != nil || res.Closed != (staffing.DownCounts{Members: 2, Watchers: 1}) {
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
		if _, err := os.Stat(filepath.Join(root, a.BlockID)); !os.IsNotExist(err) {
			t.Fatalf("moved pane %s remained after down: %v", a.Label, err)
		}
	}
}
