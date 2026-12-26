package cli

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/staffing/startrequest"

	"github.com/aq2bq/hergy/internal/app"
	"github.com/aq2bq/hergy/internal/app/teststate"
	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/options"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
)

func TestRexRefreshReplacesAStoppedBlockWithTheSameActor(t *testing.T) {
	f, root := newCLIRex(t)
	mustRun(t, "new", "demo")
	lead := cliBlock(1, "demo-lead", "exited")
	window := cliWindow(1, "demo", lead, cliBlock(2, "demo-builder", "idle"))
	registerCLIRun(t, f.proj, "demo", "demo", window)
	placeCLIWindows(t, root, window)
	cliRexCaller(t, root)
	got := mustRun(t, "refresh", "lead", "--team", "demo")
	wantCLIContains(t, got, "restarted: demo-lead")
	wantLines(t, readFile(t, filepath.Join(root, "actors")), "demo-lead")
	log := readFile(t, filepath.Join(root, "calls"))
	wantCLIContains(t, log, "run demo-lead "+window.ID, "close "+lead.ID)
	if _, err := os.Stat(filepath.Join(root, lead.ID)); !os.IsNotExist(err) {
		t.Errorf("the stopped member's old block still exists: %v", err)
	}
}

func TestRexHireUsesTheRunNameForItsWorkerWindow(t *testing.T) {
	f, root := newCLIRex(t)
	workersProject(t, f)
	for i, team := range []string{"alpha", "beta"} {
		layout := cliWindow(i+1, team, cliBlock(i+1, team+"-lead", "idle"))
		registerCLIRun(t, f.proj, team, "dev", layout)
		placeCLIWindows(t, root, layout)
	}
	cliRexCaller(t, root)
	for _, team := range []string{"alpha", "beta"} {
		out := mustRun(t, "hire", "helper", "--team", team, "--purpose", "調査", "--task", "read")
		wantCLIContains(t, out, team+"-helper")
	}
	windows, err := filepath.Glob(filepath.Join(root, "window:*"))
	if err != nil || len(windows) != 4 {
		t.Fatalf("Rex windows: %v, %v", windows, err)
	}
	wantLines(t, readFile(t, windows[0])+readFile(t, windows[1]), "worker:alpha/helper", "worker:beta/helper")
	wantCLIContains(t, mustRun(t, "status", "alpha"), "alpha-helper: idle (worker)")
	wantCLIContains(t, mustRun(t, "status", "beta"), "beta-helper: idle (worker)")
}

func TestRexAliasIsUsableDuringStartup(t *testing.T) {
	_, root := newCLIRex(t)
	mustRun(t, "new", "demo")
	cliRexCaller(t, root)
	template, err := name.ParseTemplateName("demo")
	if err != nil {
		t.Fatal(err)
	}
	var observed bool
	_, err = app.StartInstance(t.Context(), app.StartInput{
		Env: serveEnv(t), Request: startrequest.Request{Template: template, Name: "alias", Timeout: 2000},
		Now: func() time.Time { return time.Unix(100, 0) },
		Observe: func(event app.Event) {
			if event.Progress == nil || event.Progress.CreatedTab == "" {
				return
			}
			observed = true
			mustRun(t, "turns", "alias", "--log")
			mustRun(t, "tell", "human", "--team", "alias", "--from", "lead")
			wantCLIContains(t, mustRun(t, "status", "alias", "--json"), "alias-lead", "alias-builder")
		},
	})
	if err != nil || !observed {
		t.Fatalf("start with alias: progress seen=%t, error=%v", observed, err)
	}
	wantCLIContains(t, readFile(t, filepath.Join(root, "splits")), "alias-turns below 21\n")
}

func TestRexDownKeepsTheCallersBlockOnFailure(t *testing.T) {
	for _, scenario := range []string{"fail-close", "keep-block"} {
		t.Run(scenario, func(t *testing.T) {
			f, root := newCLIRex(t)
			mustRun(t, "new", "demo")
			lead, builder := cliBlock(1, "demo-lead", "idle"), cliBlock(2, "demo-builder", "idle")
			window := cliWindow(1, "demo", lead, builder)
			registerCLIRun(t, f.proj, "demo", "demo", window)
			placeCLIWindows(t, root, window)
			t.Setenv("REX_BLOCK", builder.ID)
			writeFile(t, filepath.Join(root, scenario), lead.ID+"\n")
			paths := cliTurnFiles(t, f)
			opts, err := options.Read([]string{"down", "demo"}).Command()
			if err != nil {
				t.Fatal(err)
			}
			var out, stderr bytes.Buffer
			if err := runDown(t.Context(), serveEnv(t), opts.(*options.Down), 0, &out, &stderr); err == nil {
				t.Fatalf("down succeeded on %s: %s", scenario, &out)
			}
			wantLines(t, readFile(t, filepath.Join(root, "calls")), "close "+lead.ID)
			if _, err := os.Stat(filepath.Join(root, builder.ID)); err != nil {
				t.Fatalf("down closed the caller's block: %v", err)
			}
			for _, path := range paths {
				_, err := os.Stat(path)
				if err != nil {
					t.Errorf("failed close removed turn data at %s: %v", path, err)
				}
			}
		})
	}
}

func TestRexDownRegistrationAfterReleaseOutcomes(t *testing.T) {
	for _, tc := range []struct {
		label, status, marker, stderr string
		code                          int
		registered, visible           bool
	}{
		{label: "close refused", status: "idle", marker: "fail-close", stderr: "fixture close refused", code: 1, registered: true, visible: true},
		{label: "name release deadline", status: "idle", marker: "keep-block", stderr: "demo-lead: still visible in Rex", code: 1, registered: true, visible: true},
		{label: "release read failed", status: "idle", marker: "fail-view-after-close", stderr: "session.view", code: 1, registered: true},
		{label: "close acknowledged with exited pane remaining", status: "exited", marker: "keep-block", stderr: "demo-lead: still visible in Rex", code: 1, registered: true, visible: true},
		{label: "closed and released", status: "idle"},
	} {
		t.Run(tc.label, func(t *testing.T) {
			f, root := newCLIRex(t)
			mustRun(t, "new", "demo")
			lead := cliBlock(1, "demo-lead", tc.status)
			window := cliWindow(1, "demo", lead)
			registerCLIRun(t, f.proj, "demo", "demo", window)
			placeCLIWindows(t, root, window)
			cliRexCaller(t, root)
			if tc.marker != "" {
				writeFile(t, filepath.Join(root, tc.marker), lead.ID+"\n")
			}
			opts, err := options.Read([]string{"down", "demo"}).Command()
			if err != nil {
				t.Fatal(err)
			}
			var stdout, stderr bytes.Buffer
			err = runDown(t.Context(), serveEnv(t), opts.(*options.Down), 0, &stdout, &stderr)
			var code int
			if err != nil {
				reported, ok := errors.AsType[reportedError](err)
				if !ok {
					t.Fatalf("unreported error: %v", err)
				}
				code = reported.code
			}
			if code != tc.code || !strings.Contains(stdout.String(), "closing") ||
				(tc.stderr == "" && stderr.Len() != 0) || !strings.Contains(stderr.String(), tc.stderr) {
				t.Fatalf("down exit %d, stdout %q, stderr %q (%v)", code, &stdout, &stderr, err)
			}
			t.Logf("exit %d, stdout %q, stderr %q", code, &stdout, &stderr)
			for path, exists := range map[string]bool{
				filepath.Join(root, lead.ID):                          tc.visible,
				filepath.Join(f.state, "hergy", "teams", "demo.json"): tc.registered,
			} {
				_, err := os.Stat(path)
				if (exists && err != nil) || (!exists && !os.IsNotExist(err)) {
					t.Errorf("%s exists, want %v (stat: %v)", filepath.Base(path), exists, err)
				}
			}
		})
	}
}

func TestRexWorkerDownKeepsTheHireUntilItsPaneDisappears(t *testing.T) {
	f, root := newCLIRex(t)
	mustRun(t, "new", "demo")
	lead, worker := cliBlock(1, "demo-lead", "idle"), cliBlock(2, "demo-helper", "exited")
	team := cliWindow(1, "demo", lead)
	workerTab := cliWindow(2, "worker:demo/helper", worker)
	registerCLIRun(t, f.proj, "demo", "demo", team, workerTab)
	if err := teststate.Hire("demo", teststate.Worker{Name: "demo-helper", From: "lead", Time: time.Unix(99, 0)}); err != nil {
		t.Fatal(err)
	}
	placeCLIWindows(t, root, team, workerTab)
	cliRexCaller(t, root)
	writeFile(t, filepath.Join(root, "keep-block"), worker.ID+"\n")
	opts, err := options.Read([]string{"down", "helper"}).Command()
	if err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	err = runDown(t.Context(), serveEnv(t), opts.(*options.Down), 0, &stdout, &stderr)
	reported, ok := errors.AsType[reportedError](err)
	if !ok || reported.code != 1 || !strings.Contains(stderr.String(), "demo-helper: still visible in Rex") {
		t.Fatalf("down = %v, stdout %q, stderr %q", err, &stdout, &stderr)
	}
	store, err := staffingfile.Open()
	if err != nil {
		t.Fatal(err)
	}
	teamName, err := name.ParseInstanceName("demo")
	if err != nil {
		t.Fatal(err)
	}
	state, exists, err := store.Read(teamName)
	if err != nil || !exists || len(state.Workers()) != 1 {
		t.Fatalf("worker registration after timeout = %t, %v, %v", exists, state.Workers(), err)
	}
	if err := os.Remove(filepath.Join(root, "keep-block")); err != nil {
		t.Fatal(err)
	}
	mustRun(t, "down", "helper")
	state, exists, err = store.Read(teamName)
	if err != nil || !exists || len(state.Workers()) != 0 {
		t.Fatalf("worker registration after retry = %t, %v, %v", exists, state.Workers(), err)
	}
	if _, err := os.Stat(filepath.Join(root, lead.ID)); err != nil {
		t.Fatalf("retry changed the team's other pane: %v", err)
	}
}

func TestRexResumeRefusesARegisteredExitedTeamWithAVisibleTab(t *testing.T) {
	f, root := newCLIRex(t)
	mustRun(t, "new", "demo")
	window := cliWindow(1, "demo", cliBlock(1, "demo-lead", "exited"))
	registerCLIRun(t, f.proj, "demo", "demo", window)
	placeCLIWindows(t, root, window)
	cliRexCaller(t, root)

	claude := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", claude)
	writeFile(t, filepath.Join(claude, "projects", "fixture", claudeFixtureID+".jsonl"), "")
	previous := strings.Join([]string{
		cliResumeRecord(t, f.proj, "lead", "claude", claudeFixtureID),
		cliResumeRecord(t, f.proj, "builder", "claude", claudeFixtureID),
	}, "\n")
	writeTranscriptLog(t, f, "demo", strings.ReplaceAll(previous, "alias", "demo"))
	_, stderr, code := run("up", "demo", "--resume")
	if code != 1 || !strings.Contains(stderr, "a team instance named demo is already running") {
		t.Fatalf("resume exit %d, stderr %q", code, stderr)
	}
	onlyCLIRexReads(t, root)
}

func cliTurnFiles(t *testing.T, f *fixture) []string {
	t.Helper()
	dir := filepath.Join(f.state, "hergy", "turns")
	paths := []string{filepath.Join(dir, "demo.json"), filepath.Join(dir, "demo.signals", "pending.json"),
		filepath.Join(dir, "demo.tells", "pending.json")}
	for _, path := range paths {
		writeFile(t, path, "{}\n")
	}
	return paths
}
