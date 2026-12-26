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
	displaystatus "github.com/aq2bq/hergy/internal/display/status"
	"github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/rexclient/rexfixture"
	"github.com/aq2bq/hergy/internal/turntaking"

	"github.com/aq2bq/hergy/internal/display"

	"github.com/aq2bq/hergy/internal/domain/agentkind"

	"github.com/aq2bq/hergy/internal/activity"
	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/staffing"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"

	"github.com/aq2bq/hergy/internal/rexclient/rexid"

	turnfile "github.com/aq2bq/hergy/internal/turntaking/statefile"
)

const (
	testRexSession = "session:01a27827-3a32-7de2-8311-7bab3356b0bd"
	testRexBlock   = "block:01a27827-3a33-7c5c-b1d2-efc82d98023c"
)

func TestRexActivityAndStatusFollowTheLastOwnedWorkerPane(t *testing.T) {
	for _, ending := range []string{"Rex closes the last pane", "down closes the last pane"} {
		t.Run(ending, func(t *testing.T) {
			f := newFixture(t)
			receiptTeam(t, f)
			root := teststate.RexLaunch(t)
			env := serveEnv(t)
			startRexTestTeam(t, env, "demo")
			other := rexIdentityStartInput(t)
			other.Name = "other"
			other.Destination = place.ExistingRexSession(teststate.SecondLaunchSession)
			if _, err := StartInstance(t.Context(), other); err != nil {
				t.Fatal(err)
			}
			member := MemberInput{Env: env, Instance: opsTeam(t, "demo"), Timeout: 2000, Now: fixedOpsTime}
			if _, err := Hire(t.Context(), HireInput{MemberInput: member, Name: "helper", From: "a",
				Purpose: "research", Task: "Read the outline."}); err != nil {
				t.Fatal(err)
			}
			saved := teamState(t, "demo")
			worker := requireRexIdentityAttempt(t, saved, "demo-helper")
			read := newActivityRead(env)
			check := func(want ...string) {
				t.Helper()
				list := read.List(t.Context())
				var teams []string
				for _, item := range list.Items {
					teams = append(teams, item.Name)
				}
				slices.Sort(teams)
				if !list.Rex.OK || list.Running != len(want) || !slices.Equal(teams, want) {
					t.Fatalf("activity = %+v, want running teams %v", list, want)
				}
			}

			check("demo", "other")
			for _, pane := range saved.Staffing().PlanDown().Panes() {
				if string(pane) != worker.BlockID {
					if err := os.Remove(filepath.Join(root, string(pane))); err != nil {
						t.Fatal(err)
					}
				}
			}
			main := requireRexIdentityAttempt(t, saved, "demo-a")
			if err := os.Remove(filepath.Join(root, main.WindowID)); err != nil {
				t.Fatal(err)
			}
			check("demo", "other")
			status, err := Status(t.Context(), StatusInput{MemberInput: member, Now: fixedOpsTime})
			if err != nil || len(status) != 1 || !slices.ContainsFunc(status[0].Rows, func(row displaystatus.Row) bool {
				return row.Name == worker.Label && row.Worker && row.Live
			}) {
				t.Fatalf("status with only the worker pane left = %+v, %v", status, err)
			}

			workerFile := filepath.Join(root, worker.BlockID)
			if ending == "down closes the last pane" {
				target, err := ResolveDown(downInput("demo"))
				if err != nil {
					t.Fatal(err)
				}
				out, err := DownInstance(t.Context(), DownInput{Env: env, Target: target, Timeout: 2000})
				if err != nil || out.Closed != (staffing.DownCounts{Workers: 1}) {
					t.Fatalf("down with only the worker pane left = %+v, %v", out.Closed, err)
				}
				if _, err := os.Stat(workerFile); !os.IsNotExist(err) {
					t.Fatalf("worker pane after down: %v", err)
				}
			} else {
				if err := os.Remove(workerFile); err != nil {
					t.Fatal(err)
				}
			}
			check("other")
			if ending == "Rex closes the last pane" {
				if state := teamState(t, "demo"); state.Generation() != saved.Generation() {
					t.Fatalf("launch registration changed during an activity read: %v", state.Generation())
				}
			}
		})
	}
}

func TestActivityShowsRegisteredRexTeam(t *testing.T) {
	f := newActivityFixture(t)
	log := activityRex(t, f)
	r := f.reader(t)
	list := r.List(t.Context())
	find := func(team string) int {
		return slices.IndexFunc(list.Items, func(item display.ActivityItem) bool { return item.Name == team })
	}
	index := find("rex-core")
	if index < 0 {
		t.Fatalf("missing run in %+v", list.Items)
	}
	item := list.Items[index]
	if item.Workspace.ID != testRexSession || item.Summary.State != string(activity.InstanceTerm(turntaking.WaitingTurn)) ||
		item.Summary.Turn == nil || item.Summary.Turn.Holder != "human" {
		t.Fatalf("wrong Rex activity: %+v", item)
	}
	doc, ok := r.One(t.Context(), "rex-core")
	if !ok || !slices.ContainsFunc(doc.Nodes, func(node display.ActivityNode) bool { return node.Agent.String() == "rex-core-lead" }) {
		t.Fatalf("Rex members: %+v, %t", doc, ok)
	}
	members, workers, ok := r.DownTargets("rex-core")
	if !ok || !slices.Equal(members, []string{"lead"}) || workers != 0 {
		t.Fatalf("stop preview = %q, %d, %t", members, workers, ok)
	}
	if err := r.FocusMember("rex-core", "rex-core-lead"); err != nil {
		t.Fatal(err)
	}
	if got := calls(t, log); !strings.Contains(got, fmt.Sprintf(`"block_id":"%s"`, testRexBlock)) {
		t.Fatalf("focus targeted the wrong block: %q", got)
	}
	if err := r.FocusMember("rex-core", "core-lead"); err == nil {
		t.Fatal("Rex accepted a member of another team")
	}
}

func TestSnapshotSessionUsesTheWatcherLock(t *testing.T) {
	f := newActivityFixture(t)
	activityRexWithWatcher(t, f, false)
	team, err := name.ParseInstanceName("rex-core")
	if err != nil {
		t.Fatal(err)
	}
	reader, err := openRex(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	snapshot, err := reader.Instance(t.Context(), team)
	if err != nil {
		t.Fatal(err)
	}
	runs := snapshot.Layout().Runs()
	if len(runs) != 1 || runs[0].Watching() {
		t.Fatalf("wanted one team without a watcher on the registered block, got %+v", runs)
	}
	if snapshotSession(snapshot).ByInstance[team.String()].watching {
		t.Error("team without a watcher was reported as watched")
	}
	dir := filepath.Join(f.state, "hergy")
	watcher, err := turnfile.HoldWatcher(dir, team)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = watcher.Close() })
	if !snapshotSession(snapshot).ByInstance[team.String()].watching {
		t.Error("team with a watcher outside the registered block was reported as unwatched")
	}
	if err := watcher.Close(); err != nil {
		t.Fatal(err)
	}
	if snapshotSession(snapshot).ByInstance[team.String()].watching {
		t.Error("team was still reported as watched after the watcher exited")
	}
}

func activityRex(t *testing.T, f *activityFixture) string {
	t.Helper()
	return activityRexWithWatcher(t, f, true)
}

func activityRexWithWatcher(t *testing.T, f *activityFixture, watching bool) string {
	t.Helper()
	store, err := staffingfile.Open()
	if err != nil {
		t.Fatal(err)
	}
	team, _ := name.ParseInstanceName("rex-core")
	template, _ := name.ParseTemplateName("core")
	const (
		windowID = "window:01a27827-3a32-7de2-8311-7bab3356b0bd"
		watchID  = "block:01a27827-3a33-7c5c-b1d2-efc82d98023d"
	)
	window, _ := rexid.ParseWindow(windowID)
	gen, err := store.Reserve(team, staffingfile.LaunchInputs{
		Template: template, Project: projectPath(f.proj),
		TeamYAML:  projectPath(filepath.Join(f.proj, ".hergy", "teams", "core", "team.yaml")),
		Workspace: staffingfile.Workspace{ID: testRexSession, Label: "Rex"},
	}, "", staffing.LaunchDown{})
	if err != nil {
		t.Fatal(err)
	}
	for _, pane := range []struct{ label, kind, id string }{
		{"rex-core-lead", "claude", testRexBlock}, {"rex-core-turns", "", watchID},
	} {
		var attempt staffingfile.RexAttempt
		if pane.label == "rex-core-turns" {
			attempt, err = store.StageWatcher(team, gen, pane.label)
		} else {
			attempt, err = store.NewRexAttempt(team, gen, pane.label, agentkind.FromProfile(pane.kind))
		}
		if err != nil {
			t.Fatal(err)
		}
		block, _ := rexid.ParseBlock(pane.id)
		if err := store.PlaceRexAttempt(team, gen, attempt, window, block); err != nil {
			t.Fatal(err)
		}
	}
	if err := turnfile.WriteLegacy(turnfile.Path(filepath.Join(f.state, "hergy"), team.String()), &turnfile.LegacyState{
		Instance: team.String(), Holder: "human", From: "lead", Since: activityNow.Add(-time.Minute),
	}); err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	log := filepath.Join(bin, "focus.json")
	t.Setenv("REX_BIN_DIR", bin)
	t.Setenv("REX_TEST_FOCUS_LOG", log)
	rexfixture.RexSocket(t, func(request rexfixture.RexRequest) string {
		switch request.Method {
		case "session.attach_all", "session.list":
			return fmt.Sprintf(`{"sessions":[{"session_id":%q,"label":"Rex"}]}`, testRexSession)
		case "session.view":
			return fmt.Sprintf(`{"session_id":%q,"windows":[{"window_id":%q,"label":"rex-core","layers":[{"blocks":[{"block_id":%q,"label":"rex-core-lead"},{"block_id":%q,"label":"rex-core-turns"}]}]}]}`, testRexSession, windowID, testRexBlock, watchID)
		case "com.superlogical.terminal.process":
			if request.Payload.Block == watchID {
				if watching {
					return `{"foreground":{"pid":32,"name":"hergy","path":"/usr/local/bin/hergy"}}`
				}
				return `{"foreground":{"pid":32,"name":"zsh","path":"/bin/zsh"}}`
			}
			return `{"foreground":{"pid":31,"name":"claude"}}`
		case "com.superlogical.terminal.program_status":
			return `{"records":[{"app":"claude-code","state":"idle","owner":{"pid":31,"name":"claude"}}]}`
		case "com.superlogical.terminal.format":
			return `{"content":"OK\n"}`
		}
		return ""
	})
	script := fmt.Sprintf(`#!/bin/sh
shift 2
case "$*" in
  "ls --json") echo '{"sessions":[{"session_id":"%[1]s","label":"Rex"}]}' ;;
  "api call -s %[1]s session.view")
    echo '{"session_id":"%[1]s","windows":[{"window_id":"%[2]s","label":"rex-core","layers":[{"blocks":[{"block_id":"%[3]s","label":"rex-core-lead"},{"block_id":"%[4]s","label":"rex-core-turns"}]}]}]}'
    ;;
  "block call -s %[1]s -b %[3]s process")
    echo '{"foreground":{"pid":31,"name":"claude"},"last_exit":null}'
    ;;
  "block call -s %[1]s -b %[3]s program_status")
    echo '{"records":[{"app":"claude-code","state":"idle","owner":{"pid":31,"name":"claude"}}]}'
    ;;
  "capture -s %[1]s -b %[3]s --trim --unwrap") echo 'OK' ;;
  "api call -s %[1]s session.focus_block -") cat > "$REX_TEST_FOCUS_LOG"; echo '{}' ;;
  *) exit 1 ;;
esac
`, testRexSession, windowID, testRexBlock, watchID)
	if err := os.WriteFile(filepath.Join(bin, "rex"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return log
}

func TestServeReadsDoNotStartRex(t *testing.T) {
	f := newActivityFixture(t)
	_ = activityRex(t, f)
	bin := os.Getenv("REX_BIN_DIR")
	log := filepath.Join(bin, "processes.log")
	t.Setenv("REX_TEST_PROCESS_LOG", log)
	if err := os.Rename(filepath.Join(bin, "rex"), filepath.Join(bin, "rex-fixture")); err != nil {
		t.Fatal(err)
	}
	script := `#!/bin/sh
printf '%s\n' "$*" >> "$REX_TEST_PROCESS_LOG"
exec "${0%/*}/rex-fixture" "$@"
`
	if err := os.WriteFile(filepath.Join(bin, "rex"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	r := f.reader(t)
	if got := r.List(t.Context()); !got.Rex.OK || got.Running != 1 {
		t.Fatalf("activity = %+v", got)
	}
	if _, ok := r.One(t.Context(), "rex-core"); !ok {
		t.Fatal("missing activity detail")
	}
	if got := r.Running(t.Context()); !got.Rex.OK || len(got.Instances) != 1 {
		t.Fatalf("running = %+v", got)
	}
	if got := r.Workspaces(t.Context()); len(got.Workspaces) != 1 || got.Workspaces[0].Instance != "rex-core" {
		t.Fatalf("workspaces = %+v", got)
	}
	if got, err := r.Projects(t.Context()); err != nil || got.Current.Running != 1 {
		t.Fatalf("projects = %+v, %v", got, err)
	}
	count := r.ApplyCount(t.Context())
	if got := r.Apply(t.Context()); !got.Rex.OK || got.Count != count {
		t.Fatalf("apply = %+v, count=%d", got, count)
	}
	data, err := os.ReadFile(log)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if len(data) != 0 {
		t.Fatalf("reading serve started Rex (%d calls), first: %s", strings.Count(string(data), "\n"), strings.SplitN(string(data), "\n", 2)[0])
	}
}
