package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/settings/environment"

	target "github.com/aq2bq/hergy/internal/selection"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/staffing/startrequest"

	"github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/i18n"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"

	"github.com/aq2bq/hergy/internal/app/teststate"
	"github.com/aq2bq/hergy/internal/options"
	"github.com/aq2bq/hergy/internal/staffing/statefile/launchlog"
	turnfile "github.com/aq2bq/hergy/internal/turntaking/statefile"
	"github.com/aq2bq/hergy/internal/words"
	"golang.org/x/sys/unix"
)

func startRexTestTeam(t *testing.T, env environment.Env, alias string) {
	t.Helper()
	destination := place.ExistingRexSession(teststate.LaunchSession)
	_, err := StartInstance(t.Context(), StartInput{Env: env, Now: fixedOpsTime,
		Request: startrequest.Request{Template: fixtureTemplateName(), Name: alias, Destination: destination, Timeout: 2000}})
	if err != nil {
		t.Fatalf("start %s: %v", alias, err)
	}
}

// Start a current fixture and give its member receipts the pre-system-instruction shape.
func startRexTestTeamWithLegacyReceipts(t *testing.T, env environment.Env) {
	t.Helper()
	startRexTestTeam(t, env, "demo")
	run := teamState(t, "demo")
	members := run.Members()
	for i := range members {
		members[i].Delivery, members[i].SystemBody = "", ""
	}
	store, err := staffingfile.Open()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Receive(run.Name(), run.Generation(), members); err != nil {
		t.Fatal(err)
	}
}

func fixedOpsTime() time.Time { return activityNow }

func TestRexStartAndStopAnAlias(t *testing.T) {
	f := newFixture(t)
	mustRun(t, "new", "demo")
	root := teststate.RexLaunch(t)
	env := serveEnv(t)
	t.Setenv("HERGY_TEST_REGISTRATION_PROBE", filepath.Join(os.Getenv("XDG_STATE_HOME"), "hergy", "teams", "alpha.json"))

	startRexTestTeam(t, env, " alpha ")
	state := teamState(t, "alpha")
	if state.Launch().Template.String() != "demo" || state.Launch().Workspace.ID != teststate.LaunchSession ||
		len(state.Members()) == 0 || !strings.HasPrefix(state.Members()[0].Name, "alpha-") {
		t.Fatalf("startup facts = %+v, %+v", state.Launch(), state.Members())
	}

	registration := state.Staffing().Registration()
	if registration.Startup != staffing.StartupComplete || len(registration.Bootstrap) != len(state.Members()) {
		t.Fatalf("saved startup = %s, bootstrap = %+v", registration.Startup, registration.Bootstrap)
	}
	for _, outcome := range registration.Bootstrap {
		current, exists := state.Staffing().Agent(outcome.Agent.Member.Name)
		if !exists || current.Ref != outcome.Agent || outcome.Result != staffing.ReceiptConfirmed {
			t.Fatalf("bootstrap is not tied to the placed agent: %+v", outcome)
		}
	}

	var early struct {
		Instance  string                 `json:"team"`
		Project   string                 `json:"Project"`
		Template  string                 `json:"definition"`
		TeamYAML  string                 `json:"team_yaml"`
		Workspace staffingfile.Workspace `json:"Workspace"`
		StartedAt time.Time              `json:"started_at"`
		Members   []staffingfile.Receipt `json:"Members"`
	}
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(root, "registration-at-run.json"))), &early); err != nil {
		t.Fatal(err)
	}
	if early.Instance != "alpha" || early.Template != "demo" || early.Project != f.proj ||
		early.TeamYAML != filepath.Join(f.proj, ".hergy", "teams", "demo", "team.yaml") ||
		early.Workspace.ID != teststate.LaunchSession || !early.StartedAt.Equal(activityNow) || len(early.Members) != 0 {
		t.Fatalf("Rex placement saw incomplete startup facts: %+v", early)
	}

	log, err := launchlog.Open()
	if err != nil {
		t.Fatal(err)
	}
	records, err := log.Read()
	if err != nil || len(records) != 1 || records[0].Instance != "alpha" || records[0].Command != launchlog.CommandUp || records[0].Project != f.proj || records[0].WorkspaceID != teststate.LaunchSession {
		t.Fatalf("launch history = %+v, %v", records, err)
	}
	reader := NewReader(ReaderInput{Env: env, Context: t.Context(), Now: fixedOpsTime})
	t.Cleanup(reader.Close)
	labels, workers, ok := reader.DownTargets("alpha")
	if !ok || len(labels) == 0 || workers != 0 {
		t.Fatalf("stop preview = %v, %d, %t", labels, workers, ok)
	}
	stateHome := os.Getenv("XDG_STATE_HOME")
	turn := turnfile.Path(filepath.Join(stateHome, "hergy"), "alpha")
	if err := turnfile.WriteLegacy(turn, &turnfile.LegacyState{Instance: "alpha", Holder: "lead", Since: activityNow}); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(stateHome, "hergy")
	queued := []string{turnfile.SignalDir(dir, "alpha"), turnfile.TellDir(dir, "alpha")}
	for _, path := range queued {
		writeFile(t, filepath.Join(path, "previous.json"), "{}")
	}
	logPath := turnfile.LogPath(dir, "alpha")
	writeFile(t, logPath, "previous history\n")

	t.Setenv("REX_BLOCK", testRexBlock)
	trace := filepath.Join(root, "calls")
	before := calls(t, trace)
	dry := mustRun(t, "down", "alpha", "--dry")
	if !strings.Contains(dry, "would close") || calls(t, trace) != before {
		t.Fatalf("dry stop = %s", dry)
	}
	if _, ok := reader.One(t.Context(), "alpha"); !ok {
		t.Fatal("dry stop closed the team")
	}
	result, err := reader.Down("alpha")
	if err != nil {
		t.Fatalf("stop alpha: %v", err)
	}
	if result.Closed.Members != len(labels) || result.Closed.Workers != workers {
		t.Fatalf("stop = %+v, preview members %v, workers %d", result.Closed, labels, workers)
	}
	if _, err := os.Stat(turn); !os.IsNotExist(err) {
		t.Fatalf("stopped team's turn remains: %v", err)
	}
	if _, ok := reader.One(t.Context(), "alpha"); ok {
		t.Fatal("stopped alpha is still live")
	}
	startRexTestTeam(t, env, "alpha")
	if _, err := os.Stat(turn); !os.IsNotExist(err) {
		t.Fatalf("new alpha inherited the stopped turn: %v", err)
	}
	for _, path := range queued {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("new alpha inherited old turn inputs: %v", err)
		}
	}
	if got := readFile(t, logPath); got != "previous history\n" {
		t.Fatalf("turn history was replaced: %q", got)
	}

}

func opsTeam(t *testing.T, raw string) target.Input {
	t.Helper()
	parsed, err := options.Read([]string{"reprompt", "lead", "--team", raw}).Command()
	if err != nil {
		t.Fatal(err)
	}
	return parsed.(*options.Reprompt).Instance
}

func TestRexStatusAndActivityShareTurnJudgement(t *testing.T) {
	f := newFixture(t)
	mustRun(t, "new", "demo")
	root := teststate.RexLaunch(t)
	env := serveEnv(t)
	startRexTestTeam(t, env, "demo")
	dir := filepath.Join(os.Getenv("XDG_STATE_HOME"), "hergy")
	turn := turnfile.Path(dir, "demo")
	if err := turnfile.WriteLegacy(turn, &turnfile.LegacyState{Instance: "demo", Holder: "human", From: "lead", Since: activityNow.Add(-time.Minute)}); err != nil {
		t.Fatal(err)
	}
	reader := NewReader(ReaderInput{Env: env, Context: t.Context(), Now: fixedOpsTime})
	t.Cleanup(reader.Close)
	in := StatusInput{MemberInput: MemberInput{Env: env, Instance: opsTeam(t, "demo")}, Now: fixedOpsTime}
	assertRead := func(watching bool, judgement, slug string) {
		t.Helper()
		status, err := Status(t.Context(), in)
		view := reader.List(t.Context())
		if err != nil || len(status) != 1 || !view.Rex.OK || len(view.Items) != 1 {
			t.Fatalf("status = %+v, %v; activity = %+v", status, err, view)
		}
		badge := view.Items[0].Summary
		if status[0].Watching != watching || status[0].Judgement != judgement || string(badge.State) != slug {
			t.Fatalf("status judgement = %q, watching = %t; activity summary = %+v", status[0].Judgement, status[0].Watching, badge)
		}
		if watching {
			if len(status[0].Turn) == 0 || badge.Turn == nil || badge.Turn.Holder != "human" ||
				badge.Since == nil || badge.Since.Seconds != int64(time.Minute.Seconds()) {
				t.Fatalf("watched status = %+v; activity summary = %+v", status[0], badge)
			}
		} else if len(status[0].Turn) != 0 || badge.Turn != nil {
			t.Fatalf("unwatched turn appeared: %+v / %+v", status[0].Turn, badge.Turn)
		}
	}
	assertRead(false, "stalled", "stalled")
	watcher, err := turnfile.HoldWatcher(dir, teamState(t, "demo").Name())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = watcher.Close() })
	assertRead(true, "waiting for a reply", "handed")
	if err := watcher.Close(); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(root, "status"), "working\n")
	// The shared Rex fixture serves snapshots. Open a new subscription after changing the snapshot.
	reader.Close()
	reader = NewReader(ReaderInput{Env: env, Context: t.Context(), Now: fixedOpsTime})
	t.Cleanup(reader.Close)
	assertRead(false, "working", "working")

	if _, ok := reader.One(t.Context(), "unknown"); ok {
		t.Fatal("activity returned detail for a team that was not started")
	}
	if err := os.Remove(filepath.Join(f.proj, ".hergy", "teams", "demo", "team.yaml")); err != nil {
		t.Fatal(err)
	}
	list := reader.List(t.Context())
	doc, ok := reader.One(t.Context(), "demo")
	if len(list.Items) != 1 || list.Items[0].Error == "" || !ok || len(doc.Nodes) == 0 {
		t.Fatalf("broken template disappeared: %+v / %+v", list, doc)
	}
}

func TestRexHireAndWorkerStopKeepRunFactsSeparate(t *testing.T) {
	f := newFixture(t)
	receiptTeam(t, f)
	teststate.RexLaunch(t)
	env := serveEnv(t)
	startRexTestTeam(t, env, "demo")
	log, err := launchlog.Open()
	if err != nil {
		t.Fatal(err)
	}
	before, err := log.Read()
	if err != nil {
		t.Fatal(err)
	}
	at := activityNow.Add(2 * time.Minute)
	in := MemberInput{Env: env, Instance: opsTeam(t, "demo"), Now: func() time.Time { return at }, Timeout: 2000}
	if _, err := Hire(t.Context(), HireInput{MemberInput: in, Name: "helper", From: "a", Purpose: "research", Task: "Inspect the outline."}); err != nil {
		t.Fatal(err)
	}
	state := teamState(t, "demo")
	workers := state.Workers()
	if len(workers) != 1 || workers[0].From != "a" || workers[0].Name != "demo-helper" ||
		workers[0].Tab != "worker:demo/helper" || !workers[0].Time.Equal(at) {
		t.Fatalf("workers = %+v", workers)
	}
	after, err := log.Read()
	if err != nil || len(before) != 1 || len(after) != 1 || before[0].Time != after[0].Time {
		t.Fatalf("hire history = %+v, %v", after, err)
	}

	if _, err := Hire(t.Context(), HireInput{MemberInput: in, Name: "reader", From: "a", Purpose: "research", Task: "Inspect the other outline."}); err != nil {
		t.Fatal(err)
	}
	templateFile := filepath.Join(f.proj, ".hergy", "teams", "demo", "team.yaml")
	templateBody := readFile(t, templateFile)
	writeFile(t, templateFile, "[broken")

	turn := turnfile.Path(filepath.Join(os.Getenv("XDG_STATE_HOME"), "hergy"), "demo")
	if err := turnfile.WriteLegacy(turn, &turnfile.LegacyState{Instance: "demo", Holder: "a", Since: at,
		Opened: map[string][]turnfile.LegacyOpening{"a": {{By: "b"}}, "helper": {{By: "a"}}}}); err != nil {
		t.Fatal(err)
	}
	target, err := ResolveDown(downInput("helper"))
	if err != nil || !target.IsWorker() {
		t.Fatalf("worker stop target: %t, %v", target.IsWorker(), err)
	}
	res, err := DownWorker(t.Context(), DownInput{Env: env, Target: target, Timeout: 2000, Now: fixedOpsTime})
	if err != nil || res.Closed.Workers != 1 {
		t.Fatalf("worker stop: closed=%+v, %v", res.Closed, err)
	}
	next := teamState(t, "demo")
	if len(next.Workers()) != 1 || next.Workers()[0].Name != "demo-reader" || next.Generation() != state.Generation() || len(next.Members()) != len(state.Members()) {
		t.Fatalf("worker stop changed the team: generation=%s, workers=%+v, members=%d", next.Generation(), next.Workers(), len(next.Members()))
	}
	model, saved, err := turnfile.ReadInstance(turn)
	if err != nil || model != nil || saved == nil || len(saved.Opened["helper"]) != 0 || len(saved.Opened["a"]) != 1 {
		t.Fatalf("worker stop waits = %+v, %v", saved, err)
	}
	writeFile(t, templateFile, templateBody)

	// The worker's record lives with the run. An unusable history directory must
	// not prevent a subsequent hire or add a warning about an unused file.
	if err := os.RemoveAll(log.Dir()); err != nil {
		t.Fatal(err)
	}
	writeFile(t, log.Dir(), "not a directory")
	var warnings []string
	in.Observe = func(e Event) {
		if e.Warning != "" {
			warnings = append(warnings, e.Warning)
		}
	}
	if _, err := Hire(t.Context(), HireInput{MemberInput: in, Name: "helper", From: "b", Purpose: "research", Task: "Read again."}); err == nil {
		t.Fatal("fixture unexpectedly gave b the hiring permission")
	}
	if _, err := Hire(t.Context(), HireInput{MemberInput: in, Name: "helper", From: "a", Purpose: "research", Task: "Read again."}); err != nil ||
		len(teamState(t, "demo").Workers()) != 2 || len(warnings) != 0 {
		t.Fatalf("hire without writable launch history: %v, warnings %q", err, warnings)
	}

	reader := newActivityRead(env)
	reader.now = fixedOpsTime
	preview, workerCount, ok := reader.DownTargets("demo")
	if !ok || len(preview) != 3 || workerCount != 2 {
		t.Fatalf("stop preview = %v, workers=%d, found=%t", preview, workerCount, ok)
	}
	stopped, err := reader.Down("demo")
	if err != nil || stopped.Closed.Members != len(preview) || stopped.Closed.Workers != workerCount {
		t.Fatalf("stop preview did not match closed members and workers: %+v, %v", stopped.Closed, err)
	}

}

func TestRexFailedLaunchKeepsOnlyPlacedRun(t *testing.T) {
	for _, outcome := range []struct {
		name, file, value string
		placed, recorded  bool
		receipt           staffing.ReceiptResult
	}{
		{"refuse first pane", "fail-run", "demo-lead", false, false, ""},
		{"refuse builder pane", "fail-run", "demo-builder", true, false, ""},
		{"receipt", "receipt", "", true, true, staffing.ReceiptUnconfirmed},
		{"refused prompt", "fail-prompt-demo-lead", "", true, false, staffing.ReceiptRefused},
		{"cancel before placement", "", "", false, false, ""},
	} {
		t.Run(outcome.name, func(t *testing.T) {
			newFixture(t)
			mustRun(t, "new", "demo")
			root := teststate.RexLaunch(t)
			env := serveEnv(t)
			in := StartInput{Env: env, Now: fixedOpsTime, Request: startrequest.Request{Template: fixtureTemplateName(),
				Destination: place.ExistingRexSession(teststate.LaunchSession), Timeout: 2000, Dry: true}}
			if _, err := StartInstance(t.Context(), in); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			t.Cleanup(cancel)
			if outcome.file == "" {
				in.Observe = func(e Event) {
					if e.Start != nil {
						cancel()
					}
				}
			} else {
				writeFile(t, filepath.Join(root, outcome.file), outcome.value+"\n")
			}
			in.Dry = false
			if _, err := StartInstance(ctx, in); err == nil {
				t.Fatal("up succeeded despite the fake Rex failure")
			}
			log, err := launchlog.Open()
			if err != nil {
				t.Fatal(err)
			}
			history, err := log.Read()
			if err != nil || len(history) != map[bool]int{false: 0, true: 1}[outcome.recorded] {
				t.Fatalf("dry and failed launch history: %+v, %v", history, err)
			}
			store, err := staffingfile.Open()
			if err != nil {
				t.Fatal(err)
			}
			state, exists, err := store.Read(fixtureDemoTeam())
			if err != nil || exists != outcome.placed || len(state.Members()) != 0 {
				t.Fatalf("failed run exists=%t, receipts=%d, err=%v", exists, len(state.Members()), err)
			}
			if outcome.placed {
				facts := state.Staffing().Registration()
				if facts.Startup != staffing.StartupPartial || (len(facts.Bootstrap) == 0) != (outcome.receipt == "") {
					t.Fatalf("partial startup = %s, bootstrap = %+v", facts.Startup, facts.Bootstrap)
				}
				if outcome.receipt != "" {
					if got := facts.Bootstrap[0]; got.Result != outcome.receipt || got.Agent.Member.Name != "demo-lead" {
						t.Fatalf("bootstrap = %+v, want demo-lead %s", got, outcome.receipt)
					}
				}
				if out := mustRun(t, "status"); !strings.Contains(out, "demo") {
					t.Fatalf("partially booted team was not found: %q", out)
				}
			}

		})
	}
}

func TestRexStopKeepsTurnUntilItsCleanupBoundary(t *testing.T) {
	for _, tc := range []struct {
		name, marker string
		cleanup      bool
	}{{"success", "", true}, {"close visibility timeout", "keep-block", false}, {"close refused", "fail-close", false}} {
		t.Run(tc.name, func(t *testing.T) {
			newFixture(t)
			mustRun(t, "new", "demo")
			root := teststate.RexLaunch(t)
			env := serveEnv(t)
			startRexTestTeam(t, env, "demo")
			dir := filepath.Join(os.Getenv("XDG_STATE_HOME"), "hergy")
			path := turnfile.Path(dir, "demo")
			if err := turnfile.WriteLegacy(path, &turnfile.LegacyState{Instance: "demo", Holder: "lead", Since: activityNow}); err != nil {
				t.Fatal(err)
			}
			if tc.marker != "" {
				writeFile(t, filepath.Join(root, tc.marker), "*\n")
			}
			target, err := ResolveDown(downInput("demo"))
			if err != nil {
				t.Fatal(err)
			}
			now := activityNow
			cancelled, described := 0, false
			trace := filepath.Join(root, "calls")
			original := readFile(t, trace)
			out, err := DownInstance(t.Context(), DownInput{Env: env, Target: target,
				Now:   func() time.Time { return now },
				Pause: func(d time.Duration) { now = now.Add(d) },
				Observe: func(event DownEvent) {
					if event.Plan != nil {
						described = true
						if got := readFile(t, trace); got != original {
							t.Errorf("stop plan followed a mutation: %q", got)
						}
					}
				},
				CancelPendingStart: func(team string, _ func() time.Time) {
					if team != "demo" {
						t.Errorf("cancel pending start for %q, want demo", team)
					}
					cancelled++
				},
			})
			if tc.marker == "" && (out.Closed.Members != 2 || out.Closed.Workers != 0 || out.Closed.Watchers != 1) {
				t.Fatalf("stop did not separate the watcher: %+v", out.Closed)
			}
			if !described || ((err == nil) != (tc.marker == "")) {
				t.Fatalf("stop described=%t, err=%v, out err=%v", described, err, out.OperationErr)
			}
			_, statErr := os.Stat(path)
			if tc.cleanup {
				if !os.IsNotExist(statErr) || cancelled != 1 {
					t.Fatalf("cleanup left turn %v or cancellations %d", statErr, cancelled)
				}
			} else if statErr != nil || cancelled != 0 {
				t.Fatalf("failed stop touched the turn (%v) or cancelled the launch %d times", statErr, cancelled)
			}
		})
	}
}

func TestRexLaunchStillRunsWithoutWritableHistory(t *testing.T) {
	newFixture(t)
	mustRun(t, "new", "demo")
	teststate.RexLaunch(t)
	env := serveEnv(t)
	writeFile(t, filepath.Join(os.Getenv("XDG_STATE_HOME"), "hergy", "launches"), "not a directory\n")
	var warnings []string
	_, err := StartInstance(t.Context(), StartInput{Env: env, Now: fixedOpsTime, Request: startrequest.Request{Template: fixtureTemplateName(),
		Destination: place.ExistingRexSession(teststate.LaunchSession), Timeout: 2000},
		Observe: func(e Event) {
			if e.Warning != "" {
				warnings = append(warnings, e.Warning)
			}
		}})
	prefix, _, _ := strings.Cut(i18n.T("launch.not_recorded"), "%v")
	if err != nil || len(warnings) != 1 || !strings.HasPrefix(warnings[0], prefix) ||
		len(teamState(t, "demo").Members()) != 2 {
		t.Fatalf("up without writable history: %v, warnings %q", err, warnings)
	}
}

func TestRexStartCancellationWhileWaitingKeepsTheRunWithoutHistory(t *testing.T) {
	newFixture(t)
	mustRun(t, "new", "demo")
	root := teststate.RexLaunch(t)
	env := serveEnv(t)
	writeFile(t, filepath.Join(root, "status"), "blocked\n")
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	sawQuestion, sawCancellation := false, false
	_, err := StartInstance(ctx, StartInput{Env: env, Now: fixedOpsTime, Request: startrequest.Request{Template: fixtureTemplateName(),
		Destination: place.ExistingRexSession(teststate.LaunchSession), Timeout: 2000},
		Observe: func(e Event) {
			if e.Progress != nil && e.Progress.Waiting != nil {
				sawQuestion = e.Progress.Waiting.Member == "demo-lead" && e.Progress.Waiting.Pane != ""
				cancel()
			}
			sawCancellation = sawCancellation || e.Cancelled
		}})
	if !sawQuestion || !sawCancellation || !errors.Is(err, context.Canceled) {
		t.Fatalf("question=%t, cancellation=%t, error=%v", sawQuestion, sawCancellation, err)
	}
	state := teamState(t, "demo")
	facts := state.Staffing().Registration()
	if facts.Startup != staffing.StartupCancelled || len(facts.Bootstrap) != 0 {
		t.Fatalf("cancelled startup = %s, bootstrap = %+v", facts.Startup, facts.Bootstrap)
	}
	if len(state.Members()) != 0 || strings.Contains(calls(t, filepath.Join(root, "calls")), "prompt") {
		t.Fatal("cancelled startup submitted or recorded a prompt")
	}
	log, err := launchlog.Open()
	if err != nil {
		t.Fatal(err)
	}
	if records, err := log.Read(); err != nil || len(records) != 0 {
		t.Fatalf("cancelled startup history = %+v, %v", records, err)
	}
}

func TestRexCLIStartAndDownHaveNoPerMemberProvenance(t *testing.T) {
	for _, caller := range []string{"matching PTY", "foreign PTY"} {
		t.Run(caller, func(t *testing.T) {
			f := newFixture(t)
			mustRun(t, "new", "demo")
			root := teststate.RexLaunch(t)
			leader, err := unix.Getsid(0)
			if err != nil || leader <= 0 {
				t.Fatalf("test session leader = %d, %v", leader, err)
			}
			if caller == "foreign PTY" {
				leader++
			}
			writeFile(t, filepath.Join(root, teststate.LaunchCaller+".process"), `{"child":{"pid":`+strconv.Itoa(leader)+`}}`)
			t.Setenv("REX_BLOCK", teststate.LaunchCaller)
			out, stderr, code := run("up", "demo")
			if caller == "foreign PTY" {
				if code == 0 || !strings.Contains(stderr, words.Errorf("runtime.managed-pane", i18n.English).Error()) {
					t.Fatalf("foreign caller boot = %d %s\n%s", code, out, stderr)
				}
				return
			}
			if code != 0 || !strings.Contains(out, "booted:") || !strings.Contains(out, "demo-lead") {
				t.Fatalf("up output = %d %s\n%s", code, out, stderr)
			}
			log, err := launchlog.Open()
			if err != nil {
				t.Fatal(err)
			}
			records, err := log.Read()
			if err != nil || len(records) != 1 || records[0].TeamYAML != filepath.Join(f.proj, ".hergy", "teams", "demo", "team.yaml") {
				t.Fatalf("launch template was not recorded: %+v, %v", records, err)
			}
			for _, operation := range []string{out, mustRun(t, "down", "demo")} {
				for _, unwanted := range []string{"role file:", "reads:", "member:"} {
					if strings.Contains(operation, unwanted) {
						t.Fatalf("live output exposed member provenance %q:\n%s", unwanted, operation)
					}
				}
			}
		})
	}
}

func TestRexDryWorkerAndEmptyTeamStop(t *testing.T) {
	f := newFixture(t)
	receiptTeam(t, f)
	root := teststate.RexLaunch(t)
	env := serveEnv(t)
	startRexTestTeam(t, env, "demo")
	in := MemberInput{Env: env, Instance: opsTeam(t, "demo"), Timeout: 2000, Now: fixedOpsTime}
	if _, err := Hire(t.Context(), HireInput{MemberInput: in, Name: "helper", From: "a", Purpose: "research", Task: "Inspect the outline."}); err != nil {
		t.Fatal(err)
	}
	trace := filepath.Join(root, "calls")
	before := readFile(t, trace)
	out := mustRun(t, "down", "helper", "--dry")
	if !strings.Contains(out, "worker: demo-helper") || !strings.Contains(out, "would close the tab too") || !strings.Contains(out, "would close") ||
		strings.Contains(out, "demo-a: would close") || readFile(t, trace) != before {
		t.Fatalf("worker dry stop = %s", out)
	}
	if _, stderr, code := run("down", "nowhere"); code == 0 || !strings.Contains(stderr, "neither a running team instance nor a worker") {
		t.Fatalf("down nowhere = %d %s", code, stderr)
	}
	state := teamState(t, "demo")
	member, _ := state.RexAttempt("demo-a")
	watcher, _ := state.RexAttempt("demo-turns")
	for _, label := range []string{"demo-a", "demo-b", "demo-c", "demo-helper", "demo-turns"} {
		a, ok := state.RexAttempt(label)
		if !ok {
			t.Fatalf("missing attempt %s", label)
		}
		if err := os.Remove(filepath.Join(root, a.BlockID)); err != nil {
			t.Fatal(err)
		}
	}
	if member.WindowID != watcher.WindowID {
		t.Fatal("fixture watcher moved to another window")
	}
	out = mustRun(t, "down", "demo", "--dry")
	if strings.Contains(out, "next:") || !strings.Contains(out, "nothing to close") || readFile(t, trace) != before {
		t.Fatalf("empty registered team dry stop = %s", out)
	}
}

func TestRexStateUnavailableRefusesBeforePlacingABlock(t *testing.T) {
	newFixture(t)
	mustRun(t, "new", "demo")
	root := teststate.RexLaunch(t)
	env := serveEnv(t)
	writeFile(t, filepath.Join(os.Getenv("XDG_STATE_HOME"), "hergy", "teams"), "not a directory")
	_, err := StartInstance(t.Context(), StartInput{Env: env, Now: fixedOpsTime, Request: startrequest.Request{Template: fixtureTemplateName(),
		Destination: place.ExistingRexSession(teststate.LaunchSession), Timeout: 2000}})
	if err == nil {
		t.Fatal("startup accepted an unwritable registration directory")
	}
	if got, err := filepath.Glob(filepath.Join(root, "block:*")); err != nil || len(got) != 0 {
		t.Fatalf("start placed blocks without a registration: %v, %v", got, err)
	}
	log, err := launchlog.Open()
	if err != nil {
		t.Fatal(err)
	}
	if records, err := log.Read(); err != nil || len(records) != 0 {
		t.Fatalf("start without state recorded history: %+v, %v", records, err)
	}
}

func TestRexStopsOnlyTheNamedAliasInItsWorkspace(t *testing.T) {
	newFixture(t)
	mustRun(t, "new", "demo")
	root := teststate.RexLaunch(t)
	env := serveEnv(t)
	startRexTestTeam(t, env, "alpha")
	if _, err := StartInstance(t.Context(), StartInput{Env: env, Now: fixedOpsTime, Request: startrequest.Request{Template: fixtureTemplateName(), Name: "beta",
		Destination: place.ExistingRexSession(teststate.SecondLaunchSession), Timeout: 2000}}); err != nil {
		t.Fatal(err)
	}
	reader := newActivityRead(env)
	reader.now = fixedOpsTime
	view := reader.List(t.Context())
	if len(view.Items) != 2 {
		t.Fatalf("active alias count %d, Rex=%+v", len(view.Items), view.Rex)
	}
	for _, one := range view.Items {
		want := map[string]string{"alpha": teststate.LaunchSession, "beta": teststate.SecondLaunchSession}[one.Name]
		if want == "" || one.Workspace.ID != want {
			t.Fatalf("alias %q shown in %q, want %q", one.Name, one.Workspace.ID, want)
		}
	}
	for _, team := range []string{"alpha", "beta"} {
		out := mustRun(t, "status", team)
		if !strings.Contains(out, team+"-lead") || strings.Count(out, " (from demo)") != 1 {
			t.Fatalf("status for alias %s: %s", team, out)
		}
	}
	if out := mustRun(t, "ls"); !strings.Contains(out, "running: alpha, beta") {
		t.Fatalf("ls omitted the live aliases: %s", out)
	}
	beta := teamState(t, "beta")
	t.Setenv("REX_BLOCK", teststate.LaunchCaller)
	out := mustRun(t, "down", "alpha")
	if strings.Contains(out, "beta-") {
		t.Fatalf("down alpha included beta: %s", out)
	}
	after := teamState(t, "beta")
	lead, ok := after.RexAttempt("beta-lead")
	if !ok || after.Generation() != beta.Generation() {
		t.Fatal("down alpha changed beta's registration")
	}
	if _, err := os.Stat(filepath.Join(root, lead.BlockID)); err != nil {
		t.Fatalf("down alpha closed beta's block: %v", err)
	}
	if view := reader.List(t.Context()); len(view.Items) != 1 || view.Items[0].Name != "beta" {
		t.Fatalf("activity did not drop the stopped alias: %+v", view)
	}
	if _, err := reader.Down("alpha"); err == nil {
		t.Fatal("screen stop used an earlier observation of alpha")
	}
	options, err := reader.LaunchOptions(place.Input(env.ProjectRoot.String()), "demo", "project")
	if err != nil || len(options.Clash) != 0 {
		t.Fatalf("start options kept the prior clash: %+v, %v", options.Clash, err)
	}
	free, betaBusy := false, false
	for _, option := range options.Workspaces {
		free = free || option.ID == teststate.LaunchSession && option.Selectable
		betaBusy = betaBusy || option.ID == teststate.SecondLaunchSession && !option.Selectable && option.Instance == "beta"
	}
	if !free || !betaBusy {
		t.Fatalf("start options used an older layout: %+v", options.Workspaces)
	}

	startRexTestTeam(t, env, "alpha")

}

func TestRexStoppedMemberBlocksRemainAvailableForCleanup(t *testing.T) {
	newFixture(t)
	mustRun(t, "new", "demo")
	root := teststate.RexLaunch(t)
	env := serveEnv(t)
	startRexTestTeam(t, env, "demo")
	for _, label := range []string{"demo-lead", "demo-builder"} {
		writeFile(t, filepath.Join(root, testDemoRexBlockID(t, label)+".process"), `{"last_exit":{"exit_code":0}}`)
	}
	trace := filepath.Join(root, "calls")
	before := readFile(t, trace)
	out := mustRun(t, "down", "demo", "--dry")
	for _, label := range []string{"demo-lead", "demo-builder"} {
		if !strings.Contains(out, label+": would close") || !strings.Contains(out, "no agent running") {
			t.Fatalf("dry stop omitted blocks without agents: %s", out)
		}
	}
	if readFile(t, trace) != before {
		t.Fatal("dry stop closed blocks")
	}
	t.Setenv("REX_BLOCK", teststate.LaunchCaller)
	mustRun(t, "down", "demo")
	if got := strings.TrimPrefix(readFile(t, trace), before); strings.Count(got, "close ") != 3 {
		t.Fatalf("stop did not close the two ended blocks and the watcher: %q", got)
	}
}

func TestRexStopCancellationKeepsTurnAfterFirstClose(t *testing.T) {
	newFixture(t)
	mustRun(t, "new", "demo")
	root := teststate.RexLaunch(t)
	env := serveEnv(t)
	startRexTestTeam(t, env, "demo")
	target, err := ResolveDown(downInput("demo"))
	if err != nil {
		t.Fatal(err)
	}
	path := turnfile.Path(filepath.Join(os.Getenv("XDG_STATE_HOME"), "hergy"), "demo")
	if err := turnfile.WriteLegacy(path, &turnfile.LegacyState{Instance: "demo", Holder: "lead", Since: activityNow}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	trace := filepath.Join(root, "calls")
	original := readFile(t, trace)
	out, err := DownInstance(ctx, DownInput{Env: env, Target: target, Now: fixedOpsTime, Observe: func(e DownEvent) {
		if e.Text != "" && strings.Count(strings.TrimPrefix(readFile(t, trace), original), "close ") == 1 {
			cancel()
		}
	}})
	if !errors.Is(err, context.Canceled) || out.Closed.Members != 1 || strings.Count(strings.TrimPrefix(readFile(t, trace), original), "close ") != 1 {
		t.Fatalf("cancelled stop closed %+v, err=%v", out.Closed, err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("cancelled stop cleared the previous turn: %v", err)
	}
}

func TestRexCLIAndScreenStopCloseTheCallingBlockLast(t *testing.T) {
	for _, entry := range []string{"CLI", "screen"} {
		t.Run(entry, func(t *testing.T) {
			newFixture(t)
			mustRun(t, "new", "demo")
			root := teststate.RexLaunch(t)
			env := serveEnv(t)
			startRexTestTeam(t, env, "demo")
			state := teamState(t, "demo")
			lead, ok := state.RexAttempt("demo-lead")
			if !ok {
				t.Fatal("missing lead placement")
			}
			t.Setenv("REX_BLOCK", lead.BlockID)
			dir := filepath.Join(os.Getenv("XDG_STATE_HOME"), "hergy")
			path := turnfile.Path(dir, "demo")
			if err := turnfile.WriteLegacy(path, &turnfile.LegacyState{Instance: "demo", Holder: "lead", Since: activityNow}); err != nil {
				t.Fatal(err)
			}
			if entry == "CLI" {
				mustRun(t, "down", "demo")
			} else {
				r := newActivityRead(env)
				r.now = fixedOpsTime
				if _, err := r.Down("demo"); err != nil {
					t.Fatal(err)
				}
			}
			trace := readFile(t, filepath.Join(root, "calls"))
			if !strings.HasSuffix(trace, "close "+lead.BlockID+"\n") || strings.Count(trace, "close ") != 3 {
				t.Fatalf("%s close order = %s", entry, trace)
			}
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatalf("%s stop kept the previous turn: %v", entry, err)
			}
		})
	}
}

func testDemoRexBlockID(t *testing.T, label string) string {
	t.Helper()
	attempt, ok := teamState(t, "demo").RexAttempt(label)
	if !ok || attempt.BlockID == "" {
		t.Fatalf("no Rex block for %s", label)
	}
	return attempt.BlockID
}

func TestRexDownAfterRenamingAnExitedTeamsTab(t *testing.T) {
	f := newFixture(t)
	receiptTeam(t, f)
	root := teststate.RexLaunch(t)
	env := serveEnv(t)
	startRexTestTeam(t, env, "demo")
	state := teamState(t, "demo")
	owned := state.OwnedRexPanes()
	if len(owned) == 0 || owned[0].WindowID == "" {
		t.Fatalf("missing launch placements: %+v", owned)
	}
	tab := owned[0].WindowID
	for _, attempt := range owned {
		writeFile(t, filepath.Join(root, attempt.BlockID+".process"), `{"last_exit":{"exit_code":0}}`)
	}
	writeFile(t, filepath.Join(root, tab), "renamed")
	// A person can open another pane in the same tab.
	other := "block:01a27827-3a5c-74e5-a45d-90b85942a5ff"
	writeFile(t, filepath.Join(root, other), "demo-person "+tab+"\n")
	trace := filepath.Join(root, "calls")
	writeFile(t, trace, "")
	target, err := ResolveDown(downInput("demo"))
	if err != nil {
		t.Fatal(err)
	}
	result, err := DownInstance(t.Context(), DownInput{Env: env, Target: target, Timeout: 2000, Now: fixedOpsTime})
	closed := result.Closed
	if err != nil || closed.Members+closed.Workers+closed.Watchers != len(owned) {
		t.Fatalf("down = %+v, %v, calls = %s", closed, err, readFile(t, trace))
	}
	for _, attempt := range owned {
		if _, err := os.Stat(filepath.Join(root, attempt.BlockID)); !os.IsNotExist(err) {
			t.Errorf("owned block %s was not closed: %v", attempt.BlockID, err)
		}
	}
	if _, err := os.Stat(filepath.Join(root, other)); err != nil {
		t.Errorf("unregistered block did not survive down: %v", err)
	}
	store, err := staffingfile.Open()
	if err != nil {
		t.Fatal(err)
	}
	if _, exists, err := store.Read(state.Name()); err != nil || exists {
		t.Fatalf("registration exists after down = %v, %v", exists, err)
	}
}

func TestRexDownUsesRegisteredHireAfterItsTabDisappears(t *testing.T) {
	f := newFixture(t)
	receiptTeam(t, f)
	root := teststate.RexLaunch(t)
	env := serveEnv(t)
	startRexTestTeam(t, env, "demo")
	in := MemberInput{Env: env, Instance: opsTeam(t, "demo"), Now: fixedOpsTime, Timeout: 2000}
	if _, err := Hire(t.Context(), HireInput{MemberInput: in, Name: "helper", From: "a", Purpose: "research", Task: "Read the outline."}); err != nil {
		t.Fatal(err)
	}
	state := teamState(t, "demo")
	worker, ok := state.RexAttempt("demo-helper")
	if !ok {
		t.Fatal("missing worker registration")
	}
	if err := os.Remove(filepath.Join(root, worker.BlockID)); err != nil {
		t.Fatal(err)
	}
	target, err := ResolveDown(downInput("helper"))
	if err != nil || !target.IsWorker() || !target.worker.Plan.Valid() {
		t.Fatalf("worker down target = %+v, %v", target, err)
	}
	if _, err := DownWorker(t.Context(), DownInput{Env: env, Target: target, Timeout: 2000, Now: fixedOpsTime}); err != nil {
		t.Fatal(err)
	}
	if final := teamState(t, "demo"); len(final.Workers()) != 0 || final.Generation() != state.Generation() {
		t.Fatalf("down changed more than the disappeared hire: %+v", final.Workers())
	}
}

func TestRexOnlyVisibleWatcherKeepsTheLaunchVisible(t *testing.T) {
	f := newFixture(t)
	receiptTeam(t, f)
	root := teststate.RexLaunch(t)
	startRexTestTeam(t, serveEnv(t), "demo")
	state := teamState(t, "demo")
	for _, label := range []string{"demo-a", "demo-b", "demo-c"} {
		a, ok := state.RexAttempt(label)
		if !ok {
			t.Fatalf("missing attempt %s", label)
		}
		if err := os.Remove(filepath.Join(root, a.BlockID)); err != nil {
			t.Fatal(err)
		}
	}
	out := mustRun(t, "status")
	if !strings.Contains(out, "team instance: demo") || strings.Contains(out, "demo-turns:") {
		t.Fatalf("status with only the watcher pane: %s", out)
	}
	watcher, ok := state.RexAttempt("demo-turns")
	if !ok {
		t.Fatal("missing watcher")
	}
	down := mustRun(t, "down", "demo", "--dry")
	if !strings.Contains(down, watcher.BlockID) || strings.Contains(down, "nothing to close") {
		t.Fatalf("down with only the watcher pane: %s", down)
	}
}
